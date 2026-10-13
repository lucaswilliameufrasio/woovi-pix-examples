package woovi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCreateChargeUsesDocumentedContractAndNeverRetries(t *testing.T) {
	const correlationID = "order-correlation-123"
	const amount int64 = 2599
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/charge" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Header.Get("Authorization") != "fixture-app-id" {
			t.Errorf("Authorization header missing or incorrect")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var request struct {
			CorrelationID string `json:"correlationID"`
			Value         int64  `json:"value"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if request.CorrelationID != correlationID || request.Value != amount {
			t.Errorf("request = %#v", request)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"charge":{"correlationID":%q,"value":%d,"status":"EXPIRED","expiresDate":"2026-10-12T12:00:00Z"}}`, correlationID, amount)
	}))
	defer server.Close()
	client, err := NewClient("fixture-app-id", server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	charge, err := client.CreateCharge(context.Background(), correlationID, amount)
	if err != nil {
		t.Fatal(err)
	}
	if charge.CorrelationID != correlationID || charge.Value != amount || charge.Status != ChargeExpired {
		t.Fatalf("charge = %#v", charge)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("POST count = %d, want 1", got)
	}
}

func TestCreateChargeMarksNonSuccessOutcomeUncertainWithoutRetry(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusGatewayTimeout)
	}))
	defer server.Close()
	client, err := NewClient("fixture-app-id", server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.CreateCharge(context.Background(), "order-correlation-456", 1200)
	if err == nil || !strings.Contains(err.Error(), "reconcile correlationID") {
		t.Fatalf("create error = %v, want uncertain result requiring reconciliation", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("POST count = %d, want exactly one", got)
	}
}

func TestGetChargeEscapesCorrelationIDAndValidatesResponse(t *testing.T) {
	correlationID := "merchant#part/id"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.EscapedPath() != "/api/v1/charge/merchant%23part%2Fid" {
			t.Errorf("request path = %s", r.URL.EscapedPath())
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"charge":{"correlationID":%q,"value":3100,"status":"EXPIRED","expiresDate":"2026-10-12T12:00:00Z"}}`, correlationID)
	}))
	defer server.Close()
	client, err := NewClient("fixture-app-id", server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	charge, err := client.GetCharge(context.Background(), correlationID)
	if err != nil {
		t.Fatal(err)
	}
	if charge.CorrelationID != correlationID || charge.Value != 3100 || charge.Status != ChargeExpired {
		t.Fatalf("charge = %#v", charge)
	}
}

func TestCreateChargeRejectsMismatchedAndIncompleteResponses(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "mismatched correlation", body: `{"charge":{"correlationID":"other","value":2500,"status":"EXPIRED","expiresDate":"2026-10-12T12:00:00Z"}}`},
		{name: "mismatched value", body: `{"charge":{"correlationID":"expected","value":2501,"status":"EXPIRED","expiresDate":"2026-10-12T12:00:00Z"}}`},
		{name: "active without provider code", body: `{"charge":{"correlationID":"expected","value":2500,"status":"ACTIVE","expiresDate":"2026-10-12T12:00:00Z"}}`},
		{name: "invalid expiry", body: `{"charge":{"correlationID":"expected","value":2500,"status":"EXPIRED","expiresDate":"not-a-time"}}`},
		{name: "unknown status", body: `{"charge":{"correlationID":"expected","value":2500,"status":"PENDING","expiresDate":"2026-10-12T12:00:00Z"}}`},
		{name: "multiple JSON values", body: `{"charge":{"correlationID":"expected","value":2500,"status":"EXPIRED","expiresDate":"2026-10-12T12:00:00Z"}} {}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()
			client, err := NewClient("fixture-app-id", server.URL, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.CreateCharge(context.Background(), "expected", 2500); err == nil {
				t.Fatal("invalid provider response was accepted")
			}
		})
	}
}

func TestNewClientRestrictsHostsAndRedirects(t *testing.T) {
	for _, baseURL := range []string{
		"http://api.woovi.com",
		"https://example.com",
		"https://api.woovi.com:8443",
		"https://user:password@api.woovi.com",
		"https://api.woovi.com/custom/path",
	} {
		if _, err := NewClient("fixture-app-id", baseURL, nil); err == nil {
			t.Errorf("NewClient accepted unsafe base URL %q", baseURL)
		}
	}
	if _, err := NewClient(" fixture-app-id", "https://api.woovi.com", nil); err == nil {
		t.Fatal("NewClient accepted whitespace-padded AppID")
	}

	var targetCalls atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetCalls.Add(1)
	}))
	defer target.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer origin.Close()
	client, err := NewClient("fixture-app-id", origin.URL, http.DefaultClient)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.GetCharge(context.Background(), "correlation-id"); err == nil {
		t.Fatal("redirect response was accepted")
	}
	if got := targetCalls.Load(); got != 0 {
		t.Fatalf("redirect target calls = %d, want 0", got)
	}
}

func TestEndpointEscapingRoundTripsReservedPathCharacters(t *testing.T) {
	base, err := url.Parse("http://127.0.0.1:8080")
	if err != nil {
		t.Fatal(err)
	}
	endpoint := *base
	correlationID := "a#b/c"
	endpoint.Path = "/api/v1/charge/" + correlationID
	endpoint.RawPath = "/api/v1/charge/" + url.PathEscape(correlationID)
	if got, want := endpoint.EscapedPath(), "/api/v1/charge/a%23b%2Fc"; got != want {
		t.Fatalf("escaped path = %q, want %q", got, want)
	}
}

func TestDecodeChargeRequiresObject(t *testing.T) {
	if _, err := decodeCharge([]byte(`[]`)); err == nil {
		t.Fatal("array response was accepted")
	}
	if _, err := decodeCharge([]byte(`{"charge":{}}`)); err == nil {
		t.Fatal("empty charge response was accepted")
	}
}

func TestChargeExpiryIsNormalizedToUTC(t *testing.T) {
	charge, err := decodeCharge([]byte(`{"charge":{"correlationID":"c","value":1,"status":"EXPIRED","expiresDate":"2026-10-12T15:00:00+03:00"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := charge.ExpiresAt.Format(time.RFC3339), "2026-10-12T12:00:00Z"; got != want {
		t.Fatalf("expiry = %s, want %s", got, want)
	}
}
