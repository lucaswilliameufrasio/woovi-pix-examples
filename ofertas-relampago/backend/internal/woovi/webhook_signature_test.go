package woovi

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSignatureVerifierChecksRawBodyAgainstRotatingKeySet(t *testing.T) {
	oldKey := generateRSAKey(t)
	currentKey := generateRSAKey(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"public_keys": []map[string]string{
				{"key": encodePublicKey(t, &oldKey.PublicKey)},
				{"key": encodePublicKey(t, &currentKey.PublicKey)},
			},
		})
	}))
	defer server.Close()
	verifier, err := NewSignatureVerifier(server.Client(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	rawBody := []byte("{ \"event\": \"OPENPIX:CHARGE_COMPLETED\", \"charge\": {\"status\":\"COMPLETED\"} }\n")
	signature := signBody(t, currentKey, rawBody)
	valid, err := verifier.Verify(context.Background(), rawBody, signature)
	if err != nil || !valid {
		t.Fatalf("current key signature valid=%v err=%v", valid, err)
	}
	reserialized := []byte(`{"event":"OPENPIX:CHARGE_COMPLETED","charge":{"status":"COMPLETED"}}`)
	valid, err = verifier.Verify(context.Background(), reserialized, signature)
	if err != nil || valid {
		t.Fatalf("signature over changed raw body valid=%v err=%v", valid, err)
	}
	valid, err = verifier.Verify(context.Background(), rawBody, "not-base64")
	if err != nil || valid {
		t.Fatalf("invalid base64 signature valid=%v err=%v", valid, err)
	}
	if valid, err = verifier.Verify(context.Background(), nil, signature); err == nil || valid {
		t.Fatalf("empty body result valid=%v err=%v, want rejected input", valid, err)
	}
}

func TestSignatureVerifierUsesCachedKeyWhenRefreshFails(t *testing.T) {
	key := generateRSAKey(t)
	var fail atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if fail.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"public_keys": []map[string]string{{"key": encodePublicKey(t, &key.PublicKey)}},
		})
	}))
	defer server.Close()
	verifier, err := NewSignatureVerifier(server.Client(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, time.October, 12, 12, 0, 0, 0, time.UTC)
	verifier.now = func() time.Time {
		return now
	}
	body := []byte(`{"event":"fixture-only"}`)
	signature := signBody(t, key, body)
	if valid, err := verifier.Verify(context.Background(), body, signature); err != nil || !valid {
		t.Fatalf("initial key fetch valid=%v err=%v", valid, err)
	}
	fail.Store(true)
	now = now.Add(2 * time.Hour)
	if valid, err := verifier.Verify(context.Background(), body, signature); err != nil || !valid {
		t.Fatalf("cached-key fallback valid=%v err=%v", valid, err)
	}
}

func TestSignatureVerifierRefreshesPublicKeysAfterRotation(t *testing.T) {
	oldKey := generateRSAKey(t)
	newKey := generateRSAKey(t)
	var rotated atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		key := oldKey
		if rotated.Load() {
			key = newKey
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"public_keys": []map[string]string{{"key": encodePublicKey(t, &key.PublicKey)}},
		})
	}))
	defer server.Close()
	verifier, err := NewSignatureVerifier(server.Client(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, time.October, 12, 12, 0, 0, 0, time.UTC)
	verifier.now = func() time.Time {
		return now
	}
	body := []byte(`{"event":"rotation-fixture"}`)
	oldSignature := signBody(t, oldKey, body)
	if valid, err := verifier.Verify(context.Background(), body, oldSignature); err != nil || !valid {
		t.Fatalf("old key before rotation valid=%v err=%v", valid, err)
	}
	rotated.Store(true)
	now = now.Add(publicKeysCacheTTL + time.Second)
	newSignature := signBody(t, newKey, body)
	if valid, err := verifier.Verify(context.Background(), body, newSignature); err != nil || !valid {
		t.Fatalf("new key after refresh valid=%v err=%v", valid, err)
	}
	if valid, err := verifier.Verify(context.Background(), body, oldSignature); err != nil || valid {
		t.Fatalf("removed old key after refresh valid=%v err=%v", valid, err)
	}
}

func TestSignatureVerifierFailsClosedWithoutUsableKeys(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "empty key set", body: `{"public_keys":[]}`},
		{name: "invalid PEM", body: `{"public_keys":[{"key":"invalid"}]}`},
		{name: "multiple JSON values", body: `{"public_keys":[]} {}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()
			verifier, err := NewSignatureVerifier(server.Client(), server.URL)
			if err != nil {
				t.Fatal(err)
			}
			valid, err := verifier.Verify(context.Background(), []byte("body"), "AA==")
			if err == nil || valid {
				t.Fatalf("invalid key set result valid=%v err=%v", valid, err)
			}
		})
	}
}

func TestNewSignatureVerifierRestrictsRemoteKeysEndpoint(t *testing.T) {
	for _, keysURL := range []string{
		"http://api.woovi.com/api/v1/webhook/public-keys",
		"https://example.com/api/v1/webhook/public-keys",
		"https://api.woovi.com/other-path",
		"https://api.woovi.com:8443/api/v1/webhook/public-keys",
		"https://user:password@api.woovi.com/api/v1/webhook/public-keys",
	} {
		if _, err := NewSignatureVerifier(nil, keysURL); err == nil {
			t.Errorf("NewSignatureVerifier accepted unsafe URL %q", keysURL)
		}
	}
}

func generateRSAKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func encodePublicKey(t *testing.T, key *rsa.PublicKey) string {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

func signBody(t *testing.T, key *rsa.PrivateKey, body []byte) string {
	t.Helper()
	digest := sha256.Sum256(body)
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(signature)
}

func TestSignatureVerifierRejectsOversizedSignatureHeader(t *testing.T) {
	verifier, err := NewSignatureVerifier(nil, "http://127.0.0.1:8081")
	if err != nil {
		t.Fatal(err)
	}
	valid, err := verifier.Verify(context.Background(), []byte("body"), strings.Repeat("a", 8193))
	if err == nil || valid {
		t.Fatalf("oversized signature result valid=%v err=%v", valid, err)
	}
}
