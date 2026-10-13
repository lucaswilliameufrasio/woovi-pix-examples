package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/lucaseufrasio/woovi-pix-examples/ofertas-relampago/backend/internal/woovi"
)

func TestMerchantAttemptIdempotencyAndOrderAuthorization(t *testing.T) {
	st := integrationStore(t)
	ctx := context.Background()
	if _, err := st.pool.Exec(ctx, `UPDATE offers SET total_units=3,available_units=3 WHERE id=$1`, offerID(t)); err != nil {
		t.Fatal(err)
	}
	firstOrder, err := st.CreateOrderWithAccess(ctx, testID(t), offerID(t))
	if err != nil {
		t.Fatal(err)
	}
	secondOrder, err := st.CreateOrderWithAccess(ctx, testID(t), offerID(t))
	if err != nil {
		t.Fatal(err)
	}
	key := "merchant-idempotency-key-001"
	first, created, err := st.ReserveMerchantChargeAttempt(ctx, firstOrder.ID, key, firstOrder.AccessToken)
	if err != nil || !created || first.State != "reserved" {
		t.Fatalf("first reserve attempt=%#v created=%v err=%v", first, created, err)
	}
	replay, created, err := st.ReserveMerchantChargeAttempt(ctx, firstOrder.ID, key, firstOrder.AccessToken)
	if err != nil || created || replay.ID != first.ID {
		t.Fatalf("same-key replay attempt=%#v created=%v err=%v", replay, created, err)
	}
	secondKey, created, err := st.ReserveMerchantChargeAttempt(ctx, firstOrder.ID, "merchant-idempotency-key-002", firstOrder.AccessToken)
	if err != nil || created || secondKey.ID != first.ID {
		t.Fatalf("new-key order replay attempt=%#v created=%v err=%v", secondKey, created, err)
	}
	if _, _, err := st.ReserveMerchantChargeAttempt(ctx, secondOrder.ID, key, secondOrder.AccessToken); !errors.Is(err, ErrCheckoutKeyConflict) {
		t.Fatalf("cross-order key reuse error=%v, want conflict", err)
	}
	if _, _, err := st.ReserveMerchantChargeAttempt(ctx, firstOrder.ID, "merchant-idempotency-key-003", "wrong-token"); !errors.Is(err, ErrOrderAccessUnauthorized) {
		t.Fatalf("invalid order capability error=%v", err)
	}
	if _, err := st.CreateSimulatedCharge(ctx, secondOrder.ID, secondOrder.Amount); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.ReserveMerchantChargeAttempt(ctx, secondOrder.ID, "merchant-idempotency-key-004", secondOrder.AccessToken); !errors.Is(err, ErrCheckoutNotEligible) {
		t.Fatalf("merchant checkout alongside simulator error=%v", err)
	}
}

func TestCompletedMerchantChargeQueuesOnePaymentAndReturnsNoPixPayload(t *testing.T) {
	st := integrationStore(t)
	ctx := context.Background()
	order, err := st.CreateOrderWithAccess(ctx, testID(t), offerID(t))
	if err != nil {
		t.Fatal(err)
	}
	attempt, _, err := st.ReserveMerchantChargeAttempt(ctx, order.ID, "merchant-completed-key-001", order.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := st.MarkMerchantChargeSubmitting(ctx, attempt.ID, now); err != nil {
		t.Fatal(err)
	}
	charge := woovi.Charge{CorrelationID: attempt.CorrelationID, Value: attempt.AmountCents, Status: woovi.ChargeCompleted, ExpiresAt: now.Add(time.Hour)}
	if _, err := st.RecordMerchantCharge(ctx, attempt.ID, charge, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.RecordMerchantCharge(ctx, attempt.ID, charge, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	var paymentEvents int
	if err := st.pool.QueryRow(ctx, `SELECT count(*) FROM payment_events WHERE order_id=$1`, order.ID).Scan(&paymentEvents); err != nil {
		t.Fatal(err)
	}
	if paymentEvents != 1 {
		t.Fatalf("payment event count=%d, want one", paymentEvents)
	}
	if processed, err := st.ProcessPaymentEvents(ctx, 10); err != nil || processed != 1 {
		t.Fatalf("processed=%d err=%v", processed, err)
	}
	grant, err := st.IssueMerchantCheckoutGrant(ctx, attempt.ID)
	if err != nil {
		t.Fatal(err)
	}
	if grant.Status != "paid" || grant.PixCopyPaste != "" || grant.AmountCents != order.Amount {
		t.Fatalf("paid checkout grant=%#v", grant)
	}
	status, err := st.GetMerchantCheckout(ctx, grant.ID, grant.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if status.Status != "paid" || status.PixCopyPaste != "" {
		t.Fatalf("paid checkout status=%#v", status)
	}
}

func TestWooviWebhookIsDurableDeduplicatedAndCorrelated(t *testing.T) {
	st := integrationStore(t)
	ctx := context.Background()
	order, err := st.CreateOrderWithAccess(ctx, testID(t), offerID(t))
	if err != nil {
		t.Fatal(err)
	}
	attempt, _, err := st.ReserveMerchantChargeAttempt(ctx, order.ID, "merchant-webhook-key-001", order.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.MarkMerchantChargeSubmitting(ctx, attempt.ID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	var eventHashes []string
	addHash := func(value string) string {
		digest := sha256.Sum256([]byte(value))
		hash := hex.EncodeToString(digest[:])
		eventHashes = append(eventHashes, hash)
		return hash
	}
	t.Cleanup(func() {
		for _, hash := range eventHashes {
			if _, err := st.pool.Exec(context.Background(), `DELETE FROM woovi_webhook_events WHERE event_hash=$1`, hash); err != nil {
				t.Errorf("cleanup webhook event: %v", err)
			}
		}
	})
	completed := woovi.WebhookEvent{
		Event:         woovi.EventChargeCompleted,
		CorrelationID: attempt.CorrelationID,
		Value:         attempt.AmountCents,
		ChargeStatus:  string(woovi.ChargeCompleted),
		PixStatus:     woovi.PixStatusConfirmed,
	}
	completedHash := addHash("completed-event-1")
	result, err := st.PersistWooviWebhook(ctx, completedHash, completed)
	if err != nil || result.Disposition != "accepted" || result.Duplicate {
		t.Fatalf("persist completed webhook result=%#v err=%v", result, err)
	}
	result, err = st.PersistWooviWebhook(ctx, completedHash, completed)
	if err != nil || !result.Duplicate {
		t.Fatalf("duplicate webhook result=%#v err=%v", result, err)
	}
	mismatch := completed
	mismatch.Value++
	mismatchHash := addHash("completed-event-wrong-value")
	result, err = st.PersistWooviWebhook(ctx, mismatchHash, mismatch)
	if err != nil || result.Disposition != "quarantined" {
		t.Fatalf("mismatched webhook result=%#v err=%v", result, err)
	}
	unknown := completed
	unknown.CorrelationID = "unknown-correlation"
	unknownHash := addHash("completed-event-unknown-correlation")
	result, err = st.PersistWooviWebhook(ctx, unknownHash, unknown)
	if err != nil || result.Disposition != "quarantined" {
		t.Fatalf("unknown correlation result=%#v err=%v", result, err)
	}
	expired := woovi.WebhookEvent{
		Event:         woovi.EventChargeExpired,
		CorrelationID: attempt.CorrelationID,
		Value:         attempt.AmountCents,
		ChargeStatus:  string(woovi.ChargeExpired),
	}
	expiredHash := addHash("expired-after-completed")
	result, err = st.PersistWooviWebhook(ctx, expiredHash, expired)
	if err != nil || result.Disposition != "accepted" {
		t.Fatalf("late expired webhook result=%#v err=%v", result, err)
	}
	var paymentEvents int
	if err := st.pool.QueryRow(ctx, `SELECT count(*) FROM payment_events WHERE order_id=$1`, order.ID).Scan(&paymentEvents); err != nil {
		t.Fatal(err)
	}
	if paymentEvents != 1 {
		t.Fatalf("deduplicated payment event count=%d, want one", paymentEvents)
	}
	if processed, err := st.ProcessPaymentEvents(ctx, 10); err != nil || processed != 1 {
		t.Fatalf("processed=%d err=%v", processed, err)
	}
	current, err := st.GetOrder(ctx, order.ID)
	if err != nil || current.State != "paid" {
		t.Fatalf("order=%#v err=%v", current, err)
	}
	var dispositions int
	if err := st.pool.QueryRow(ctx, `SELECT count(*) FROM woovi_webhook_events WHERE event_hash=ANY($1) AND disposition='quarantined'`, eventHashes).Scan(&dispositions); err != nil {
		t.Fatal(err)
	}
	if dispositions != 2 {
		t.Fatalf("quarantined event count=%d, want 2", dispositions)
	}
}

func TestMerchantAttemptRetryAfterConfirmedExpiryCreatesNewReference(t *testing.T) {
	st := integrationStore(t)
	ctx := context.Background()
	order, err := st.CreateOrderWithAccess(ctx, testID(t), offerID(t))
	if err != nil {
		t.Fatal(err)
	}
	first, created, err := st.ReserveMerchantChargeAttempt(ctx, order.ID, "merchant-expired-key-001", order.AccessToken)
	if err != nil || !created {
		t.Fatalf("first attempt=%#v created=%v err=%v", first, created, err)
	}
	if err := st.MarkMerchantChargeSubmitting(ctx, first.ID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := st.RecordMerchantCharge(ctx, first.ID, woovi.Charge{CorrelationID: first.CorrelationID, Value: first.AmountCents, Status: woovi.ChargeExpired, ExpiresAt: now.Add(time.Minute)}, now); err != nil {
		t.Fatal(err)
	}
	second, created, err := st.ReserveMerchantChargeAttempt(ctx, order.ID, "merchant-expired-key-002", order.AccessToken)
	if err != nil || !created || second.ID == first.ID || second.CorrelationID == first.CorrelationID {
		t.Fatalf("retry attempt=%#v created=%v err=%v", second, created, err)
	}
}

func TestConcurrentMerchantKeysReserveOnlyOneProviderAttempt(t *testing.T) {
	st := integrationStore(t)
	ctx := context.Background()
	order, err := st.CreateOrderWithAccess(ctx, testID(t), offerID(t))
	if err != nil {
		t.Fatal(err)
	}
	const callers = 12
	start := make(chan struct{})
	results := make(chan MerchantChargeAttempt, callers)
	errs := make(chan error, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			<-start
			attempt, _, err := st.ReserveMerchantChargeAttempt(ctx, order.ID, fmt.Sprintf("merchant-concurrent-key-%04d", index), order.AccessToken)
			if err != nil {
				errs <- err
				return
			}
			results <- attempt
		}(i)
	}
	close(start)
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Errorf("reserve concurrent attempt: %v", err)
	}
	var attemptID string
	count := 0
	for attempt := range results {
		if attemptID == "" {
			attemptID = attempt.ID
		}
		if attempt.ID != attemptID {
			t.Errorf("concurrent attempts differ: %q and %q", attemptID, attempt.ID)
		}
		count++
	}
	if count != callers {
		t.Fatalf("successful reservations=%d, want %d", count, callers)
	}
	var attempts int
	if err := st.pool.QueryRow(ctx, `SELECT count(*) FROM merchant_charge_attempts WHERE order_id=$1`, order.ID).Scan(&attempts); err != nil {
		t.Fatal(err)
	}
	if attempts != 1 {
		t.Fatalf("persisted provider attempts=%d, want one", attempts)
	}
}
