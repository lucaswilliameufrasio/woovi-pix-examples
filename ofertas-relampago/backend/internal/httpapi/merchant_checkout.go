package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/lucaseufrasio/woovi-pix-examples/ofertas-relampago/backend/internal/store"
	"github.com/lucaseufrasio/woovi-pix-examples/ofertas-relampago/backend/internal/woovi"
)

var errMerchantDependency = errors.New("merchant provider operation failed")

type MerchantChargeProvider interface {
	CreateCharge(context.Context, string, int64) (woovi.Charge, error)
	GetCharge(context.Context, string) (woovi.Charge, error)
}

type WebhookSignatureVerifier interface {
	Verify(context.Context, []byte, string) (bool, error)
}

const merchantChargePersistenceTimeout = 2 * time.Second

func (a API) issueMerchantCheckout(w http.ResponseWriter, r *http.Request) {
	orderToken := checkoutBearer(r)
	if orderToken == "" {
		writeError(w, http.StatusUnauthorized, "ORDER_UNAUTHORIZED")
		return
	}
	if len(r.Header.Values("Idempotency-Key")) != 1 || !validCheckoutKey(r.Header.Get("Idempotency-Key")) {
		writeValidationError(w, "idempotency_key", "informe uma chave ASCII de 16 a 128 caracteres, sem espaços")
		return
	}
	orderID := r.PathValue("order_id")
	if orderID == "" || len(orderID) > 200 || strings.TrimSpace(orderID) != orderID {
		writeValidationError(w, "order_id", "informe um identificador de pedido válido")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	if len(body) != 0 {
		writeError(w, http.StatusBadRequest, "MALFORMED_REQUEST")
		return
	}
	attempt, created, err := a.Store.ReserveMerchantChargeAttempt(r.Context(), orderID, r.Header.Get("Idempotency-Key"), orderToken)
	if err != nil {
		writeMerchantCheckoutError(w, err)
		return
	}
	attempt, err = a.resolveMerchantChargeAttempt(r.Context(), attempt)
	if err != nil {
		writeMerchantCheckoutError(w, err)
		return
	}
	grant, err := a.Store.IssueMerchantCheckoutGrant(r.Context(), attempt.ID)
	if err != nil {
		writeMerchantCheckoutError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, struct {
		store.MerchantCheckoutGrant
		Currency string `json:"currency"`
	}{MerchantCheckoutGrant: grant, Currency: "BRL"})
}

func (a API) resolveMerchantChargeAttempt(ctx context.Context, attempt store.MerchantChargeAttempt) (store.MerchantChargeAttempt, error) {
	if a.MerchantChargeProvider == nil {
		return store.MerchantChargeAttempt{}, errors.New("merchant charge provider is not configured")
	}
	if attempt.State == "reserved" {
		err := a.Store.MarkMerchantChargeSubmitting(ctx, attempt.ID, time.Now().UTC())
		if err == nil {
			charge, createErr := a.MerchantChargeProvider.CreateCharge(ctx, attempt.CorrelationID, attempt.AmountCents)
			if createErr != nil {
				return store.MerchantChargeAttempt{}, markMerchantChargeUnknown(a.Store, ctx, attempt.ID)
			}
			stored, err := a.Store.RecordMerchantCharge(ctx, attempt.ID, charge, time.Now().UTC())
			if err != nil {
				return store.MerchantChargeAttempt{}, markMerchantChargeUnknown(a.Store, ctx, attempt.ID)
			}
			return stored, nil
		}
		if !errors.Is(err, store.ErrMerchantChargeInProgress) {
			return store.MerchantChargeAttempt{}, err
		}
		attempt, err = a.Store.GetMerchantChargeAttempt(ctx, attempt.ID)
		if err != nil {
			return store.MerchantChargeAttempt{}, err
		}
	}
	if attempt.State == "submitting" || attempt.State == "unknown" {
		charge, err := a.MerchantChargeProvider.GetCharge(ctx, attempt.CorrelationID)
		if err != nil {
			return store.MerchantChargeAttempt{}, markMerchantChargeUnknown(a.Store, ctx, attempt.ID)
		}
		stored, err := a.Store.RecordMerchantCharge(ctx, attempt.ID, charge, time.Now().UTC())
		if err != nil {
			return store.MerchantChargeAttempt{}, markMerchantChargeUnknown(a.Store, ctx, attempt.ID)
		}
		return stored, nil
	}
	if attempt.State == "created" && attempt.ProviderStatus == string(woovi.ChargeActive) && !attempt.ExpiresAt.After(time.Now().UTC()) {
		charge, err := a.MerchantChargeProvider.GetCharge(ctx, attempt.CorrelationID)
		if err != nil {
			return store.MerchantChargeAttempt{}, errMerchantDependency
		}
		stored, err := a.Store.RecordMerchantCharge(ctx, attempt.ID, charge, time.Now().UTC())
		if err != nil {
			return store.MerchantChargeAttempt{}, errMerchantDependency
		}
		return stored, nil
	}
	if attempt.State == "resolved" && attempt.ExpiresAt.IsZero() {
		charge, err := a.MerchantChargeProvider.GetCharge(ctx, attempt.CorrelationID)
		if err != nil {
			return store.MerchantChargeAttempt{}, errMerchantDependency
		}
		stored, err := a.Store.RecordMerchantCharge(ctx, attempt.ID, charge, time.Now().UTC())
		if err != nil {
			return store.MerchantChargeAttempt{}, errMerchantDependency
		}
		return stored, nil
	}
	if attempt.State != "created" && attempt.State != "resolved" {
		return store.MerchantChargeAttempt{}, store.ErrMerchantChargeInProgress
	}
	return attempt, nil
}

func markMerchantChargeUnknown(st *store.Store, ctx context.Context, attemptID string) error {
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), merchantChargePersistenceTimeout)
	defer cancel()
	if err := st.MarkMerchantChargeUnknown(persistCtx, attemptID, "provider_outcome_uncertain", time.Now().UTC()); err != nil {
		return errors.Join(errMerchantDependency, err)
	}
	return errMerchantDependency
}

func (a API) getLocalCheckout(w http.ResponseWriter, r *http.Request) {
	token := checkoutBearer(r)
	if token != "" {
		checkout, err := a.Store.GetMerchantCheckout(r.Context(), r.PathValue("checkout_id"), token)
		if err == nil {
			writeJSON(w, http.StatusOK, struct {
				store.MerchantCheckout
				Currency string `json:"currency"`
			}{MerchantCheckout: checkout, Currency: "BRL"})
			return
		}
		if !errors.Is(err, store.ErrCheckoutUnauthorized) {
			writeMerchantCheckoutError(w, err)
			return
		}
	}
	a.getLocalCheckoutSimulation(w, r)
}

func (a API) wooviWebhook(w http.ResponseWriter, r *http.Request) {
	if a.WebhookVerifier == nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND")
		return
	}
	if len(r.Header.Values("x-webhook-signature")) != 1 {
		writeError(w, http.StatusUnauthorized, "WEBHOOK_UNAUTHORIZED")
		return
	}
	rawBody, err := io.ReadAll(http.MaxBytesReader(w, r.Body, wooviMaxWebhookBodyBytes))
	if err != nil {
		writeDecodeError(w, err)
		return
	}
	valid, err := a.WebhookVerifier.Verify(r.Context(), rawBody, r.Header.Get("x-webhook-signature"))
	if err != nil {
		writeError(w, http.StatusBadGateway, "DEPENDENCY_REQUEST")
		return
	}
	if !valid {
		writeError(w, http.StatusUnauthorized, "WEBHOOK_UNAUTHORIZED")
		return
	}
	digest := sha256.Sum256(rawBody)
	eventHash := hex.EncodeToString(digest[:])
	event, err := woovi.DecodeWebhookEvent(rawBody)
	if err != nil {
		_, persistErr := a.Store.PersistInvalidWooviWebhook(r.Context(), eventHash, "malformed_signed_payload")
		if persistErr != nil {
			writeError(w, http.StatusInternalServerError, "UNEXPECTED_ERROR")
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "accepted"})
		return
	}
	if _, err := a.Store.PersistWooviWebhook(r.Context(), eventHash, event); err != nil {
		writeError(w, http.StatusInternalServerError, "UNEXPECTED_ERROR")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "accepted"})
}

const wooviMaxWebhookBodyBytes = 1 << 20

func writeMerchantCheckoutError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrOrderAccessUnauthorized):
		writeError(w, http.StatusUnauthorized, "ORDER_UNAUTHORIZED")
	case errors.Is(err, store.ErrCheckoutUnauthorized):
		writeError(w, http.StatusUnauthorized, "CHECKOUT_UNAUTHORIZED")
	case errors.Is(err, store.ErrCheckoutKeyConflict), errors.Is(err, store.ErrChargeConflict):
		writeError(w, http.StatusConflict, "IDEMPOTENCY_CONFLICT")
	case errors.Is(err, store.ErrCheckoutNotEligible):
		writeError(w, http.StatusPreconditionFailed, "CHECKOUT_NOT_ELIGIBLE")
	case errors.Is(err, store.ErrCheckoutPaymentException):
		writePreconditionError(w, "PAYMENT_EXCEPTION", map[string]any{"order_state": "payment_exception"})
	case errors.Is(err, errMerchantDependency):
		writeError(w, http.StatusBadGateway, "DEPENDENCY_REQUEST")
	case errors.Is(err, store.ErrMerchantChargeInProgress):
		writeError(w, http.StatusConflict, "CHECKOUT_PROCESSING")
	default:
		writeError(w, http.StatusInternalServerError, "UNEXPECTED_ERROR")
	}
}
