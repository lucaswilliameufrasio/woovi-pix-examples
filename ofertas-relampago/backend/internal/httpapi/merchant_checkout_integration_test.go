package httpapi

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lucaseufrasio/woovi-pix-examples/ofertas-relampago/backend/internal/store"
	"github.com/lucaseufrasio/woovi-pix-examples/ofertas-relampago/backend/internal/testdb"
	"github.com/lucaseufrasio/woovi-pix-examples/ofertas-relampago/backend/internal/woovi"
)

func TestMerchantCheckoutReconcilesTimeoutWithGETAndNeverRepeatsPOST(t *testing.T) {
	t.Setenv("DEMO_MODE", "true")
	dbURL := testdb.URL(t)
	ctx := context.Background()
	st, pool, order := merchantHTTPFixture(t, ctx, dbURL, 2700)
	const appID = "fixture-only-app-id"
	var postCount, getCount atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != appID {
			t.Errorf("provider Authorization header is missing")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/charge":
			postCount.Add(1)
			var request struct {
				CorrelationID string `json:"correlationID"`
				Value         int64  `json:"value"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Errorf("decode provider request: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if request.Value != order.Amount || request.CorrelationID == "" {
				t.Errorf("provider request=%#v, amount should come from order", request)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusGatewayTimeout)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/v1/charge/"):
			getCount.Add(1)
			correlationID := strings.TrimPrefix(r.URL.Path, "/api/v1/charge/")
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"charge":{"correlationID":%q,"value":%d,"status":"EXPIRED","expiresDate":"2026-10-12T12:00:00Z"}}`, correlationID, order.Amount)
		default:
			t.Errorf("unexpected provider request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()
	provider, err := woovi.NewClient(appID, server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	handler := (API{Store: st, MerchantChargeProvider: provider}).Handler()
	const idempotencyKey = "merchant-timeout-key-0001"
	unauthorized := merchantCheckoutRequest(handler, order.ID, idempotencyKey, "", "")
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized checkout status=%d body=%s", unauthorized.Code, unauthorized.Body.String())
	}
	malformed := merchantCheckoutRequest(handler, order.ID, idempotencyKey, order.AccessToken, `{"amount_cents":1}`)
	if malformed.Code != http.StatusBadRequest {
		t.Fatalf("client-selected amount status=%d body=%s", malformed.Code, malformed.Body.String())
	}
	first := merchantCheckoutRequest(handler, order.ID, idempotencyKey, order.AccessToken, "")
	if first.Code != http.StatusBadGateway || !strings.Contains(first.Body.String(), `"error_code":"DEPENDENCY_REQUEST"`) {
		t.Fatalf("uncertain create status=%d body=%s", first.Code, first.Body.String())
	}
	var state string
	if err := pool.QueryRow(ctx, `SELECT state FROM merchant_charge_attempts WHERE order_id=$1`, order.ID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "unknown" {
		t.Fatalf("durable outcome state=%q, want unknown", state)
	}
	st.Close()
	st, err = store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	handler = (API{Store: st, MerchantChargeProvider: provider}).Handler()
	reconciled := merchantCheckoutRequest(handler, order.ID, idempotencyKey, order.AccessToken, "")
	if reconciled.Code != http.StatusOK {
		t.Fatalf("GET reconciliation status=%d body=%s", reconciled.Code, reconciled.Body.String())
	}
	var response map[string]any
	if err := json.Unmarshal(reconciled.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["status"] != "expired" || response["amount_cents"] != float64(order.Amount) || response["pix_copy_paste"] != nil {
		t.Fatalf("reconciled checkout response=%#v", response)
	}
	if postCount.Load() != 1 || getCount.Load() != 1 {
		t.Fatalf("provider POST=%d GET=%d, want one each", postCount.Load(), getCount.Load())
	}
	var attempts int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM merchant_charge_attempts WHERE order_id=$1`, order.ID).Scan(&attempts); err != nil {
		t.Fatal(err)
	}
	if attempts != 1 {
		t.Fatalf("provider attempt rows=%d, want one", attempts)
	}
}

func TestMerchantWebhookVerifiesRawSignatureDeduplicatesAndQueuesPayment(t *testing.T) {
	t.Setenv("DEMO_MODE", "true")
	dbURL := testdb.URL(t)
	ctx := context.Background()
	st, pool, order := merchantHTTPFixture(t, ctx, dbURL, 5200)
	const appID = "fixture-only-app-id"
	var correlationID string
	var lookupCount atomic.Int32
	chargeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/charge":
			var request struct {
				CorrelationID string `json:"correlationID"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Errorf("decode provider request: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			correlationID = request.CorrelationID
			w.WriteHeader(http.StatusGatewayTimeout)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/v1/charge/"):
			lookupCount.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"charge":{"correlationID":%q,"value":%d,"status":"COMPLETED","expiresDate":"2026-10-12T12:00:00Z"}}`, correlationID, order.Amount)
		default:
			t.Errorf("unexpected provider request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer chargeServer.Close()
	provider, err := woovi.NewClient(appID, chargeServer.URL, chargeServer.Client())
	if err != nil {
		t.Fatal(err)
	}
	key := generateWebhookTestKey(t)
	keysServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"public_keys": []map[string]string{{"key": encodeWebhookTestPublicKey(t, &key.PublicKey)}},
		})
	}))
	defer keysServer.Close()
	verifier, err := woovi.NewSignatureVerifier(keysServer.Client(), keysServer.URL)
	if err != nil {
		t.Fatal(err)
	}
	handler := (API{Store: st, MerchantChargeProvider: provider, WebhookVerifier: verifier}).Handler()
	const idempotencyKey = "merchant-webhook-key-0001"
	unknown := merchantCheckoutRequest(handler, order.ID, idempotencyKey, order.AccessToken, "")
	if unknown.Code != http.StatusBadGateway {
		t.Fatalf("uncertain charge status=%d body=%s", unknown.Code, unknown.Body.String())
	}
	if correlationID == "" {
		t.Fatal("provider request did not receive a correlationID")
	}
	var attemptState string
	if err := pool.QueryRow(ctx, `SELECT state FROM merchant_charge_attempts WHERE correlation_id=$1`, correlationID).Scan(&attemptState); err != nil {
		t.Fatal(err)
	}
	if attemptState != "unknown" {
		t.Fatalf("attempt state=%q, want unknown", attemptState)
	}
	completedBody := []byte(fmt.Sprintf(`{"event":"OPENPIX:CHARGE_COMPLETED","charge":{"correlationID":%q,"value":%d,"status":"COMPLETED"},"pix":{"status":"CONFIRMED"}}`, correlationID, order.Amount))
	invalidSignature := postSignedWooviWebhook(handler, completedBody, "invalid-signature")
	if invalidSignature.Code != http.StatusUnauthorized {
		t.Fatalf("invalid signature status=%d body=%s", invalidSignature.Code, invalidSignature.Body.String())
	}
	validSignature := signWebhookBody(t, key, completedBody)
	accepted := postSignedWooviWebhook(handler, completedBody, validSignature)
	if accepted.Code != http.StatusAccepted {
		t.Fatalf("valid webhook status=%d body=%s", accepted.Code, accepted.Body.String())
	}
	duplicate := postSignedWooviWebhook(handler, completedBody, validSignature)
	if duplicate.Code != http.StatusAccepted {
		t.Fatalf("duplicate webhook status=%d body=%s", duplicate.Code, duplicate.Body.String())
	}
	wrongAmount := []byte(fmt.Sprintf(`{"event":"OPENPIX:CHARGE_COMPLETED","charge":{"correlationID":%q,"value":%d,"status":"COMPLETED"},"pix":{"status":"CONFIRMED"}}`, correlationID, order.Amount+1))
	quarantined := postSignedWooviWebhook(handler, wrongAmount, signWebhookBody(t, key, wrongAmount))
	if quarantined.Code != http.StatusAccepted {
		t.Fatalf("signed inconsistent event status=%d body=%s", quarantined.Code, quarantined.Body.String())
	}
	var payments, acceptedEvents, quarantinedEvents int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM payment_events WHERE order_id=$1`, order.ID).Scan(&payments); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE disposition='accepted'),count(*) FILTER(WHERE disposition='quarantined') FROM woovi_webhook_events WHERE correlation_id=$1`, correlationID).Scan(&acceptedEvents, &quarantinedEvents); err != nil {
		t.Fatal(err)
	}
	if payments != 1 || acceptedEvents != 1 || quarantinedEvents != 1 {
		t.Fatalf("persisted payments=%d accepted webhooks=%d quarantined=%d", payments, acceptedEvents, quarantinedEvents)
	}
	if processed, err := st.ProcessPaymentEvents(ctx, 10); err != nil || processed != 1 {
		t.Fatalf("processed=%d err=%v", processed, err)
	}
	updated, err := st.GetOrder(ctx, order.ID)
	if err != nil || updated.State != "paid" {
		t.Fatalf("order=%#v err=%v", updated, err)
	}
	paidCheckout := merchantCheckoutRequest(handler, order.ID, idempotencyKey, order.AccessToken, "")
	if paidCheckout.Code != http.StatusOK {
		t.Fatalf("completed webhook checkout status=%d body=%s", paidCheckout.Code, paidCheckout.Body.String())
	}
	var paidSession map[string]any
	if err := json.Unmarshal(paidCheckout.Body.Bytes(), &paidSession); err != nil {
		t.Fatal(err)
	}
	if paidSession["status"] != "paid" || paidSession["expires_at"] == nil || paidSession["pix_copy_paste"] != nil || lookupCount.Load() != 1 {
		t.Fatalf("webhook-reconciled paid session=%#v lookups=%d", paidSession, lookupCount.Load())
	}
}

func merchantHTTPFixture(t *testing.T, ctx context.Context, dbURL string, price int64) (*store.Store, *pgxpool.Pool, store.OrderAccess) {
	t.Helper()
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	st, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	offerID := "merchant-http-" + testUnique(t)
	if _, err := pool.Exec(ctx, `INSERT INTO offers(id,title,price_cents,total_units,available_units,reservation_ttl_seconds) VALUES($1,'Merchant integration', $2,1,1,120)`, offerID, price); err != nil {
		t.Fatal(err)
	}
	order, err := st.CreateOrderWithAccess(ctx, "merchant-order-"+testUnique(t), offerID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM woovi_webhook_events WHERE correlation_id IN (SELECT correlation_id FROM merchant_charge_attempts WHERE order_id=$1)`, order.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM payment_events WHERE order_id=$1`, order.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM simulated_charges WHERE order_id=$1`, order.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM orders WHERE id=$1`, order.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM offers WHERE id=$1`, offerID)
	})
	return st, pool, order
}

func merchantCheckoutRequest(handler http.Handler, orderID, key, orderToken, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/customer/orders/"+orderID+"/pix-checkout", strings.NewReader(body))
	req.Header.Set("Idempotency-Key", key)
	if orderToken != "" {
		req.Header.Set("Authorization", "Bearer "+orderToken)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func postSignedWooviWebhook(handler http.Handler, body []byte, signature string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/webhooks/woovi", bytes.NewReader(body))
	req.Header.Set("x-webhook-signature", signature)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func generateWebhookTestKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func encodeWebhookTestPublicKey(t *testing.T, key *rsa.PublicKey) string {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

func signWebhookBody(t *testing.T, key *rsa.PrivateKey, body []byte) string {
	t.Helper()
	digest := sha256.Sum256(body)
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(signature)
}
