package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/lucaseufrasio/woovi-pix-examples/ofertas-relampago/backend/internal/woovi"
)

var ErrMerchantChargeInProgress = errors.New("merchant charge outcome is not yet known")

const merchantCheckoutSchema = `CREATE TABLE IF NOT EXISTS merchant_charge_attempts (
	attempt_id text PRIMARY KEY, order_id text NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
	correlation_id text NOT NULL UNIQUE, amount_cents bigint NOT NULL CHECK(amount_cents>0),
	state text NOT NULL CHECK(state IN ('reserved','submitting','unknown','created','resolved')),
	provider_status text CHECK(provider_status IN ('ACTIVE','COMPLETED','EXPIRED')),
	br_code text, expires_at timestamptz, last_error_code text,
	created_at timestamptz NOT NULL DEFAULT clock_timestamp(), updated_at timestamptz NOT NULL DEFAULT clock_timestamp());
	CREATE INDEX IF NOT EXISTS merchant_charge_attempts_order_idx ON merchant_charge_attempts(order_id,created_at DESC);
	CREATE TABLE IF NOT EXISTS merchant_checkout_idempotency_keys (
	key_hash text PRIMARY KEY CHECK(length(key_hash)=64), order_id text NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
	attempt_id text NOT NULL REFERENCES merchant_charge_attempts(attempt_id) ON DELETE CASCADE,
	created_at timestamptz NOT NULL DEFAULT clock_timestamp());
	CREATE INDEX IF NOT EXISTS merchant_checkout_keys_attempt_idx ON merchant_checkout_idempotency_keys(attempt_id);
	CREATE TABLE IF NOT EXISTS merchant_checkout_sessions (
	checkout_id text PRIMARY KEY, attempt_id text NOT NULL UNIQUE REFERENCES merchant_charge_attempts(attempt_id) ON DELETE CASCADE,
	created_at timestamptz NOT NULL DEFAULT clock_timestamp());
	CREATE TABLE IF NOT EXISTS merchant_checkout_grants (
	token_hash text PRIMARY KEY CHECK(length(token_hash)=64), checkout_id text NOT NULL REFERENCES merchant_checkout_sessions(checkout_id) ON DELETE CASCADE,
	created_at timestamptz NOT NULL DEFAULT clock_timestamp(), expires_at timestamptz NOT NULL CHECK(expires_at>created_at));
	CREATE INDEX IF NOT EXISTS merchant_checkout_grants_session_idx ON merchant_checkout_grants(checkout_id);
	CREATE TABLE IF NOT EXISTS woovi_webhook_events (
	event_hash text PRIMARY KEY CHECK(length(event_hash)=64), event_type text NOT NULL DEFAULT '',
	correlation_id text NOT NULL DEFAULT '', amount_cents bigint NOT NULL DEFAULT 0 CHECK(amount_cents>=0),
	charge_status text NOT NULL DEFAULT '', pix_status text NOT NULL DEFAULT '',
	disposition text NOT NULL CHECK(disposition IN ('pending','accepted','ignored','quarantined')),
	safe_error_code text, received_at timestamptz NOT NULL DEFAULT clock_timestamp(), processed_at timestamptz);`

type MerchantChargeAttempt struct {
	ID             string
	OrderID        string
	CorrelationID  string
	AmountCents    int64
	State          string
	ProviderStatus string
	BRCode         string
	ExpiresAt      time.Time
}

type MerchantCheckout struct {
	ID           string    `json:"checkout_id"`
	OrderID      string    `json:"order_id"`
	AmountCents  int64     `json:"amount_cents"`
	Status       string    `json:"status"`
	ChargeStatus string    `json:"charge_status"`
	ExpiresAt    time.Time `json:"expires_at"`
	PixCopyPaste string    `json:"pix_copy_paste,omitempty"`
}

type MerchantCheckoutGrant struct {
	MerchantCheckout
	AccessToken    string    `json:"access_token"`
	TokenExpiresAt time.Time `json:"token_expires_at"`
}

type WooviWebhookResult struct {
	Duplicate   bool
	Disposition string
}

func (s *Store) ReserveMerchantChargeAttempt(ctx context.Context, orderID, idempotencyKey, orderToken string) (MerchantChargeAttempt, bool, error) {
	if orderID == "" || len(orderID) > 200 || strings.TrimSpace(orderID) != orderID || !validMerchantIdempotencyKey(idempotencyKey) || len(orderToken) != 64 {
		return MerchantChargeAttempt{}, false, ErrOrderAccessUnauthorized
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return MerchantChargeAttempt{}, false, err
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()
	if err := authorizeOrderAccess(ctx, tx, orderID, orderToken); err != nil {
		return MerchantChargeAttempt{}, false, err
	}
	keyHash := credentialHash(idempotencyKey)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "merchant-checkout-key:"+keyHash); err != nil {
		return MerchantChargeAttempt{}, false, err
	}
	attempt, found, err := findMerchantAttemptByKey(ctx, tx, keyHash, orderID)
	if err != nil {
		return MerchantChargeAttempt{}, false, err
	}
	if found {
		if err := authorizeOrderAccess(ctx, tx, orderID, orderToken); err != nil {
			return MerchantChargeAttempt{}, false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return MerchantChargeAttempt{}, false, err
		}
		return attempt, false, nil
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "merchant-checkout-order:"+orderID); err != nil {
		return MerchantChargeAttempt{}, false, err
	}
	attempt, found, err = findMerchantAttemptByKey(ctx, tx, keyHash, orderID)
	if err != nil {
		return MerchantChargeAttempt{}, false, err
	}
	if found {
		if err := authorizeOrderAccess(ctx, tx, orderID, orderToken); err != nil {
			return MerchantChargeAttempt{}, false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return MerchantChargeAttempt{}, false, err
		}
		return attempt, false, nil
	}
	var amount int64
	var orderState string
	var orderExpiresAt, now time.Time
	if err := tx.QueryRow(ctx, `SELECT amount_cents,state,expires_at,clock_timestamp() FROM orders WHERE id=$1 FOR UPDATE`, orderID).
		Scan(&amount, &orderState, &orderExpiresAt, &now); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MerchantChargeAttempt{}, false, ErrOrderAccessUnauthorized
		}
		return MerchantChargeAttempt{}, false, err
	}
	if err := authorizeOrderAccess(ctx, tx, orderID, orderToken); err != nil {
		return MerchantChargeAttempt{}, false, err
	}
	if orderState != "pending_payment" || !orderExpiresAt.After(now) {
		return MerchantChargeAttempt{}, false, ErrCheckoutNotEligible
	}
	var hasSimulatedCharge bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM simulated_charges WHERE order_id=$1)`, orderID).Scan(&hasSimulatedCharge); err != nil {
		return MerchantChargeAttempt{}, false, err
	}
	if hasSimulatedCharge {
		return MerchantChargeAttempt{}, false, ErrCheckoutNotEligible
	}
	attempt, err = findReusableMerchantAttempt(ctx, tx, orderID)
	created := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !created {
		return MerchantChargeAttempt{}, false, err
	}
	if created {
		attemptID, err := randomCheckoutID()
		if err != nil {
			return MerchantChargeAttempt{}, false, err
		}
		correlationID, err := randomCheckoutID()
		if err != nil {
			return MerchantChargeAttempt{}, false, err
		}
		attempt = MerchantChargeAttempt{
			ID:            attemptID,
			OrderID:       orderID,
			CorrelationID: correlationID,
			AmountCents:   amount,
			State:         "reserved",
		}
		if _, err := tx.Exec(ctx, `INSERT INTO merchant_charge_attempts(attempt_id,order_id,correlation_id,amount_cents,state) VALUES($1,$2,$3,$4,'reserved')`, attempt.ID, attempt.OrderID, attempt.CorrelationID, attempt.AmountCents); err != nil {
			return MerchantChargeAttempt{}, false, err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO merchant_checkout_idempotency_keys(key_hash,order_id,attempt_id) VALUES($1,$2,$3)`, keyHash, orderID, attempt.ID); err != nil {
		return MerchantChargeAttempt{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return MerchantChargeAttempt{}, false, err
	}
	return attempt, created, nil
}

func validMerchantIdempotencyKey(key string) bool {
	if len(key) < 16 || len(key) > 128 {
		return false
	}
	for _, char := range key {
		if char < '!' || char > '~' {
			return false
		}
	}
	return true
}

func findMerchantAttemptByKey(ctx context.Context, tx pgx.Tx, keyHash, orderID string) (MerchantChargeAttempt, bool, error) {
	var storedOrderID, attemptID string
	err := tx.QueryRow(ctx, `SELECT order_id,attempt_id FROM merchant_checkout_idempotency_keys WHERE key_hash=$1 FOR UPDATE`, keyHash).Scan(&storedOrderID, &attemptID)
	if errors.Is(err, pgx.ErrNoRows) {
		return MerchantChargeAttempt{}, false, nil
	}
	if err != nil {
		return MerchantChargeAttempt{}, false, err
	}
	if storedOrderID != orderID {
		return MerchantChargeAttempt{}, false, ErrCheckoutKeyConflict
	}
	attempt, err := scanMerchantAttempt(tx.QueryRow(ctx, merchantAttemptSelect+` WHERE attempt_id=$1`, attemptID))
	if err != nil {
		return MerchantChargeAttempt{}, false, err
	}
	return attempt, true, nil
}

const merchantAttemptSelect = `SELECT attempt_id,order_id,correlation_id,amount_cents,state,COALESCE(provider_status,''),COALESCE(br_code,''),expires_at FROM merchant_charge_attempts`

type merchantAttemptRow interface {
	Scan(...any) error
}

func scanMerchantAttempt(row merchantAttemptRow) (MerchantChargeAttempt, error) {
	var attempt MerchantChargeAttempt
	var expiresAt pgtype.Timestamptz
	err := row.Scan(&attempt.ID, &attempt.OrderID, &attempt.CorrelationID, &attempt.AmountCents, &attempt.State, &attempt.ProviderStatus, &attempt.BRCode, &expiresAt)
	if err != nil {
		return MerchantChargeAttempt{}, err
	}
	if expiresAt.Valid {
		attempt.ExpiresAt = expiresAt.Time.UTC()
	}
	return attempt, nil
}

func findReusableMerchantAttempt(ctx context.Context, tx pgx.Tx, orderID string) (MerchantChargeAttempt, error) {
	rows, err := tx.Query(ctx, merchantAttemptSelect+` WHERE order_id=$1 ORDER BY created_at DESC FOR UPDATE`, orderID)
	if err != nil {
		return MerchantChargeAttempt{}, err
	}
	defer rows.Close()
	for rows.Next() {
		attempt, err := scanMerchantAttempt(rows)
		if err != nil {
			return MerchantChargeAttempt{}, err
		}
		if attempt.State == "resolved" && attempt.ProviderStatus == string(woovi.ChargeExpired) {
			continue
		}
		return attempt, nil
	}
	if err := rows.Err(); err != nil {
		return MerchantChargeAttempt{}, err
	}
	return MerchantChargeAttempt{}, pgx.ErrNoRows
}

func (s *Store) GetMerchantChargeAttempt(ctx context.Context, attemptID string) (MerchantChargeAttempt, error) {
	return scanMerchantAttempt(s.pool.QueryRow(ctx, merchantAttemptSelect+` WHERE attempt_id=$1`, attemptID))
}

func (s *Store) MarkMerchantChargeSubmitting(ctx context.Context, attemptID string, now time.Time) error {
	result, err := s.pool.Exec(ctx, `UPDATE merchant_charge_attempts SET state='submitting',updated_at=$2 WHERE attempt_id=$1 AND state='reserved'`, attemptID, now)
	if err != nil {
		return err
	}
	if result.RowsAffected() != 1 {
		return ErrMerchantChargeInProgress
	}
	return nil
}

func (s *Store) MarkMerchantChargeUnknown(ctx context.Context, attemptID, safeErrorCode string, now time.Time) error {
	if len(safeErrorCode) > 64 {
		return errors.New("safe provider error code exceeds its limit")
	}
	result, err := s.pool.Exec(ctx, `UPDATE merchant_charge_attempts SET state='unknown',last_error_code=$2,updated_at=$3 WHERE attempt_id=$1 AND state='submitting'`, attemptID, safeErrorCode, now)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 1 {
		return nil
	}
	var providerStatus string
	err = s.pool.QueryRow(ctx, `SELECT COALESCE(provider_status,'') FROM merchant_charge_attempts WHERE attempt_id=$1`, attemptID).Scan(&providerStatus)
	if err != nil {
		return err
	}
	if providerStatus == string(woovi.ChargeCompleted) || providerStatus == string(woovi.ChargeExpired) {
		return nil
	}
	return ErrMerchantChargeInProgress
}

func (s *Store) RecordMerchantCharge(ctx context.Context, attemptID string, charge woovi.Charge, now time.Time) (MerchantChargeAttempt, error) {
	if charge.CorrelationID == "" || charge.Value <= 0 || charge.ExpiresAt.IsZero() ||
		(charge.Status != woovi.ChargeActive && charge.Status != woovi.ChargeCompleted && charge.Status != woovi.ChargeExpired) ||
		(charge.Status == woovi.ChargeActive && (charge.BRCode == "" || !charge.ExpiresAt.After(now))) {
		return MerchantChargeAttempt{}, errors.New("invalid provider charge result")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return MerchantChargeAttempt{}, err
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()
	attempt, err := scanMerchantAttempt(tx.QueryRow(ctx, merchantAttemptSelect+` WHERE attempt_id=$1 FOR UPDATE`, attemptID))
	if err != nil {
		return MerchantChargeAttempt{}, err
	}
	if charge.CorrelationID != attempt.CorrelationID || charge.Value != attempt.AmountCents {
		return MerchantChargeAttempt{}, errors.New("provider charge result does not match the reserved amount and correlationID")
	}
	finalStatus, err := mergeProviderChargeStatus(attempt.ProviderStatus, string(charge.Status))
	if err != nil {
		return MerchantChargeAttempt{}, err
	}
	state := "created"
	brCode := charge.BRCode
	expiresAt := charge.ExpiresAt
	if finalStatus == string(woovi.ChargeCompleted) || finalStatus == string(woovi.ChargeExpired) {
		state = "resolved"
		brCode = ""
	}
	if attempt.ProviderStatus == string(woovi.ChargeCompleted) || attempt.ProviderStatus == string(woovi.ChargeExpired) {
		finalStatus = attempt.ProviderStatus
		state = "resolved"
		brCode = ""
		if !attempt.ExpiresAt.IsZero() {
			expiresAt = attempt.ExpiresAt
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE merchant_charge_attempts SET state=$2,provider_status=$3,br_code=NULLIF($4,''),expires_at=$5,last_error_code=NULL,updated_at=$6 WHERE attempt_id=$1`, attemptID, state, finalStatus, brCode, expiresAt, now); err != nil {
		return MerchantChargeAttempt{}, err
	}
	if finalStatus == string(woovi.ChargeCompleted) {
		if err := persistMerchantPaidEvent(ctx, tx, attempt.OrderID, "woovi-completed:"+attempt.CorrelationID); err != nil {
			return MerchantChargeAttempt{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return MerchantChargeAttempt{}, err
	}
	attempt.State, attempt.ProviderStatus, attempt.BRCode, attempt.ExpiresAt = state, finalStatus, brCode, expiresAt.UTC()
	return attempt, nil
}

func mergeProviderChargeStatus(current, observed string) (string, error) {
	valid := func(status string) bool {
		return status == "" || status == string(woovi.ChargeActive) || status == string(woovi.ChargeCompleted) || status == string(woovi.ChargeExpired)
	}
	if !valid(current) || !valid(observed) || observed == "" {
		return "", errors.New("invalid provider charge status")
	}
	if current == string(woovi.ChargeCompleted) || observed == string(woovi.ChargeCompleted) {
		return string(woovi.ChargeCompleted), nil
	}
	if current == string(woovi.ChargeExpired) || observed == string(woovi.ChargeExpired) {
		return string(woovi.ChargeExpired), nil
	}
	return string(woovi.ChargeActive), nil
}

func persistMerchantPaidEvent(ctx context.Context, tx pgx.Tx, orderID, eventKey string) error {
	id, err := randomCheckoutID()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO payment_events(id,order_id,event_type,event_key) VALUES($1,$2,'paid',$3) ON CONFLICT(event_key) DO NOTHING`, id, orderID, eventKey); err != nil {
		return err
	}
	var existingOrderID string
	if err := tx.QueryRow(ctx, `SELECT order_id FROM payment_events WHERE event_key=$1`, eventKey).Scan(&existingOrderID); err != nil {
		return err
	}
	if existingOrderID != orderID {
		return ErrEventKeyConflict
	}
	return nil
}

func (s *Store) IssueMerchantCheckoutGrant(ctx context.Context, attemptID string) (MerchantCheckoutGrant, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return MerchantCheckoutGrant{}, err
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()
	attempt, err := scanMerchantAttempt(tx.QueryRow(ctx, merchantAttemptSelect+` WHERE attempt_id=$1 FOR UPDATE`, attemptID))
	if err != nil {
		return MerchantCheckoutGrant{}, err
	}
	if attempt.ProviderStatus == "" || (attempt.State != "created" && attempt.State != "resolved") {
		return MerchantCheckoutGrant{}, ErrMerchantChargeInProgress
	}
	var orderState string
	if err := tx.QueryRow(ctx, `SELECT state FROM orders WHERE id=$1 FOR UPDATE`, attempt.OrderID).Scan(&orderState); err != nil {
		return MerchantCheckoutGrant{}, err
	}
	if orderState == "payment_exception" {
		return MerchantCheckoutGrant{}, ErrCheckoutPaymentException
	}
	var checkoutID string
	err = tx.QueryRow(ctx, `SELECT checkout_id FROM merchant_checkout_sessions WHERE attempt_id=$1`, attemptID).Scan(&checkoutID)
	if errors.Is(err, pgx.ErrNoRows) {
		checkoutID, err = randomCheckoutID()
		if err != nil {
			return MerchantCheckoutGrant{}, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO merchant_checkout_sessions(checkout_id,attempt_id) VALUES($1,$2)`, checkoutID, attemptID); err != nil {
			return MerchantCheckoutGrant{}, err
		}
	} else if err != nil {
		return MerchantCheckoutGrant{}, err
	}
	var tokenBytes [32]byte
	if _, err := rand.Read(tokenBytes[:]); err != nil {
		return MerchantCheckoutGrant{}, err
	}
	token := hex.EncodeToString(tokenBytes[:])
	var tokenExpiresAt time.Time
	if err := tx.QueryRow(ctx, `INSERT INTO merchant_checkout_grants(token_hash,checkout_id,expires_at) VALUES($1,$2,clock_timestamp()+interval '10 minutes') RETURNING expires_at`, credentialHash(token), checkoutID).Scan(&tokenExpiresAt); err != nil {
		return MerchantCheckoutGrant{}, err
	}
	checkout, err := readMerchantCheckout(ctx, tx, checkoutID)
	if err != nil {
		return MerchantCheckoutGrant{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return MerchantCheckoutGrant{}, err
	}
	return MerchantCheckoutGrant{MerchantCheckout: checkout, AccessToken: token, TokenExpiresAt: tokenExpiresAt}, nil
}

func (s *Store) GetMerchantCheckout(ctx context.Context, checkoutID, token string) (MerchantCheckout, error) {
	if len(token) != 64 {
		return MerchantCheckout{}, ErrCheckoutUnauthorized
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return MerchantCheckout{}, err
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()
	var allowed bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM merchant_checkout_grants WHERE checkout_id=$1 AND token_hash=$2 AND expires_at>clock_timestamp())`, checkoutID, credentialHash(token)).Scan(&allowed); err != nil {
		return MerchantCheckout{}, err
	}
	if !allowed {
		return MerchantCheckout{}, ErrCheckoutUnauthorized
	}
	checkout, err := readMerchantCheckout(ctx, tx, checkoutID)
	if errors.Is(err, pgx.ErrNoRows) {
		return MerchantCheckout{}, ErrCheckoutUnauthorized
	}
	if err != nil {
		return MerchantCheckout{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return MerchantCheckout{}, err
	}
	return checkout, nil
}

func readMerchantCheckout(ctx context.Context, tx pgx.Tx, checkoutID string) (MerchantCheckout, error) {
	var checkout MerchantCheckout
	var providerStatus, orderState string
	var providerExpiresAt pgtype.Timestamptz
	var orderExpiresAt, now time.Time
	err := tx.QueryRow(ctx, `SELECT c.checkout_id,a.order_id,a.amount_cents,COALESCE(a.provider_status,''),COALESCE(a.br_code,''),a.expires_at,o.state,o.expires_at,clock_timestamp()
		FROM merchant_checkout_sessions c JOIN merchant_charge_attempts a USING(attempt_id) JOIN orders o ON o.id=a.order_id WHERE c.checkout_id=$1`, checkoutID).
		Scan(&checkout.ID, &checkout.OrderID, &checkout.AmountCents, &providerStatus, &checkout.PixCopyPaste, &providerExpiresAt, &orderState, &orderExpiresAt, &now)
	if err != nil {
		return MerchantCheckout{}, err
	}
	if orderState == "payment_exception" {
		return MerchantCheckout{}, ErrCheckoutPaymentException
	}
	if !providerExpiresAt.Valid {
		return MerchantCheckout{}, errors.New("provider charge expiry is not yet reconciled")
	}
	checkout.ChargeStatus = providerStatus
	checkout.ExpiresAt = providerExpiresAt.Time.UTC()
	switch {
	case providerStatus == string(woovi.ChargeCompleted) && orderState != "paid":
		return MerchantCheckout{}, ErrMerchantChargeInProgress
	case orderState == "paid":
		checkout.Status = "paid"
	case orderState == "expired" || providerStatus == string(woovi.ChargeExpired) || !orderExpiresAt.After(now) || !providerExpiresAt.Time.After(now):
		checkout.Status = "expired"
	case providerStatus == string(woovi.ChargeActive):
		if checkout.PixCopyPaste == "" {
			return MerchantCheckout{}, errors.New("active merchant checkout is missing provider-issued brCode")
		}
		checkout.Status = "pending"
	default:
		return MerchantCheckout{}, ErrMerchantChargeInProgress
	}
	if checkout.Status != "pending" {
		checkout.PixCopyPaste = ""
	}
	return checkout, nil
}

func (s *Store) PersistWooviWebhook(ctx context.Context, eventHash string, event woovi.WebhookEvent) (WooviWebhookResult, error) {
	if len(eventHash) != 64 {
		return WooviWebhookResult{}, errors.New("invalid Woovi webhook event hash")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return WooviWebhookResult{}, err
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()
	tag, err := tx.Exec(ctx, `INSERT INTO woovi_webhook_events(event_hash,event_type,correlation_id,amount_cents,charge_status,pix_status,disposition)
		VALUES($1,$2,$3,$4,$5,$6,'pending') ON CONFLICT(event_hash) DO NOTHING`, eventHash, event.Event, event.CorrelationID, max(event.Value, int64(0)), event.ChargeStatus, event.PixStatus)
	if err != nil {
		return WooviWebhookResult{}, err
	}
	if tag.RowsAffected() == 0 {
		if err := tx.Commit(ctx); err != nil {
			return WooviWebhookResult{}, err
		}
		return WooviWebhookResult{Duplicate: true, Disposition: "duplicate"}, nil
	}
	disposition, safeErrorCode := classifyWooviWebhook(event)
	if disposition != "accepted" {
		if err := setWooviWebhookDisposition(ctx, tx, eventHash, disposition, safeErrorCode); err != nil {
			return WooviWebhookResult{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return WooviWebhookResult{}, err
		}
		return WooviWebhookResult{Disposition: disposition}, nil
	}
	attempt, err := scanMerchantAttempt(tx.QueryRow(ctx, merchantAttemptSelect+` WHERE correlation_id=$1 FOR UPDATE`, event.CorrelationID))
	if errors.Is(err, pgx.ErrNoRows) {
		disposition, safeErrorCode = "quarantined", "unknown_correlation"
	} else if err != nil {
		return WooviWebhookResult{}, err
	} else if attempt.AmountCents != event.Value {
		disposition, safeErrorCode = "quarantined", "amount_mismatch"
	} else {
		observedStatus := event.ChargeStatus
		finalStatus, mergeErr := mergeProviderChargeStatus(attempt.ProviderStatus, observedStatus)
		if mergeErr != nil {
			disposition, safeErrorCode = "quarantined", "invalid_provider_status"
		} else {
			state := "resolved"
			if _, err := tx.Exec(ctx, `UPDATE merchant_charge_attempts SET state=$2,provider_status=$3,br_code=NULL,updated_at=clock_timestamp() WHERE attempt_id=$1`, attempt.ID, state, finalStatus); err != nil {
				return WooviWebhookResult{}, err
			}
			if event.Event == woovi.EventChargeCompleted {
				if err := persistMerchantPaidEvent(ctx, tx, attempt.OrderID, "woovi-completed:"+attempt.CorrelationID); err != nil {
					return WooviWebhookResult{}, err
				}
			}
			disposition = "accepted"
		}
	}
	if err := setWooviWebhookDisposition(ctx, tx, eventHash, disposition, safeErrorCode); err != nil {
		return WooviWebhookResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return WooviWebhookResult{}, err
	}
	return WooviWebhookResult{Disposition: disposition}, nil
}

func (s *Store) PersistInvalidWooviWebhook(ctx context.Context, eventHash, safeErrorCode string) (WooviWebhookResult, error) {
	if len(eventHash) != 64 || safeErrorCode == "" || len(safeErrorCode) > 64 {
		return WooviWebhookResult{}, errors.New("invalid quarantined Woovi webhook metadata")
	}
	tag, err := s.pool.Exec(ctx, `INSERT INTO woovi_webhook_events(event_hash,disposition,safe_error_code)
		VALUES($1,'quarantined',$2) ON CONFLICT(event_hash) DO NOTHING`, eventHash, safeErrorCode)
	if err != nil {
		return WooviWebhookResult{}, err
	}
	if tag.RowsAffected() == 0 {
		return WooviWebhookResult{Duplicate: true, Disposition: "duplicate"}, nil
	}
	return WooviWebhookResult{Disposition: "quarantined"}, nil
}

func classifyWooviWebhook(event woovi.WebhookEvent) (string, string) {
	if event.Event == woovi.EventChargeCompleted {
		if event.CorrelationID == "" || event.Value <= 0 || event.ChargeStatus != string(woovi.ChargeCompleted) || event.PixStatus != woovi.PixStatusConfirmed {
			return "quarantined", "inconsistent_completed_event"
		}
		return "accepted", ""
	}
	if event.Event == woovi.EventChargeExpired {
		if event.CorrelationID == "" || event.Value <= 0 || event.ChargeStatus != string(woovi.ChargeExpired) {
			return "quarantined", "inconsistent_expired_event"
		}
		return "accepted", ""
	}
	return "ignored", "unsupported_event"
}

func setWooviWebhookDisposition(ctx context.Context, tx pgx.Tx, eventHash, disposition, safeErrorCode string) error {
	_, err := tx.Exec(ctx, `UPDATE woovi_webhook_events SET disposition=$2,safe_error_code=NULLIF($3,''),processed_at=clock_timestamp() WHERE event_hash=$1`, eventHash, disposition, safeErrorCode)
	if err != nil {
		return fmt.Errorf("update Woovi webhook disposition: %w", err)
	}
	return nil
}
