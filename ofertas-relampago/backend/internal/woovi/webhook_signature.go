package woovi

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	defaultPublicKeysURL = "https://api.woovi.com/api/v1/webhook/public-keys"
	maxPublicKeysBytes   = 1 << 20
	maxWebhookBodyBytes  = 1 << 20
	publicKeysCacheTTL   = time.Hour
	keyRequestTimeout    = 5 * time.Second
)

type SignatureVerifier struct {
	client *http.Client
	url    string

	mu        sync.Mutex
	keys      []*rsa.PublicKey
	refreshed time.Time
	now       func() time.Time
}

func NewSignatureVerifier(client *http.Client, keysURL string) (*SignatureVerifier, error) {
	if keysURL == "" {
		keysURL = defaultPublicKeysURL
	}
	parsed, err := url.Parse(keysURL)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("invalid Woovi public keys URL")
	}
	if !allowedKeysURL(parsed) {
		return nil, errors.New("woovi public keys URL must use an official HTTPS endpoint or loopback HTTP")
	}
	if client == nil {
		client = &http.Client{}
	}
	safeClient := *client
	safeClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &SignatureVerifier{client: &safeClient, url: parsed.String(), now: time.Now}, nil
}

func allowedKeysURL(parsed *url.URL) bool {
	host := strings.ToLower(parsed.Hostname())
	if parsed.Scheme == "https" {
		if parsed.Port() != "" && parsed.Port() != "443" {
			return false
		}
		return (host == "api.woovi.com" || host == "api.woovi-sandbox.com") && parsed.Path == "/api/v1/webhook/public-keys"
	}
	if parsed.Scheme != "http" {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Verify validates x-webhook-signature over the exact raw HTTP body bytes.
// JSON parsing must happen only after this method returns valid=true.
func (v *SignatureVerifier) Verify(ctx context.Context, rawBody []byte, encodedSignature string) (bool, error) {
	if len(rawBody) == 0 || len(rawBody) > maxWebhookBodyBytes || encodedSignature == "" || len(encodedSignature) > 8192 {
		return false, errors.New("invalid webhook signature input")
	}
	signature, err := base64.StdEncoding.DecodeString(encodedSignature)
	if err != nil {
		return false, nil
	}
	keys, err := v.publicKeys(ctx)
	if err != nil {
		return false, err
	}
	digest := sha256.Sum256(rawBody)
	for _, key := range keys {
		if rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature) == nil {
			return true, nil
		}
	}
	return false, nil
}

func (v *SignatureVerifier) publicKeys(ctx context.Context) ([]*rsa.PublicKey, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if len(v.keys) > 0 && v.now().Sub(v.refreshed) < publicKeysCacheTTL {
		return v.keys, nil
	}
	keys, err := v.fetchKeys(ctx)
	if err != nil {
		if len(v.keys) > 0 {
			return v.keys, nil
		}
		return nil, err
	}
	v.keys = keys
	v.refreshed = v.now()
	return v.keys, nil
}

func (v *SignatureVerifier) fetchKeys(ctx context.Context) ([]*rsa.PublicKey, error) {
	requestCtx, cancel := context.WithTimeout(ctx, keyRequestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, v.url, nil)
	if err != nil {
		return nil, fmt.Errorf("build Woovi public keys request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	response, err := v.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("fetch Woovi public keys: %w", err)
	}
	defer func() {
		_ = response.Body.Close()
	}()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch Woovi public keys returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxPublicKeysBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read Woovi public keys response: %w", err)
	}
	if len(body) > maxPublicKeysBytes {
		return nil, errors.New("woovi public keys response exceeds size limit")
	}
	var responseBody struct {
		PublicKeys []struct {
			Key string `json:"key"`
		} `json:"public_keys"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	if err := decoder.Decode(&responseBody); err != nil {
		return nil, fmt.Errorf("decode Woovi public keys response: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, errors.New("woovi public keys response contains multiple JSON values")
		}
		return nil, fmt.Errorf("decode Woovi public keys response: %w", err)
	}
	if len(responseBody.PublicKeys) == 0 || len(responseBody.PublicKeys) > 32 {
		return nil, errors.New("woovi public keys set is empty or exceeds its limit")
	}
	keys := make([]*rsa.PublicKey, 0, len(responseBody.PublicKeys))
	for _, entry := range responseBody.PublicKeys {
		block, _ := pem.Decode([]byte(entry.Key))
		if block == nil || block.Type != "PUBLIC KEY" {
			return nil, errors.New("woovi public keys set contains invalid PEM")
		}
		parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("parse Woovi public key: %w", err)
		}
		key, ok := parsed.(*rsa.PublicKey)
		if !ok || key.Size() < 256 {
			return nil, errors.New("woovi webhook keys must be RSA-2048 or stronger")
		}
		keys = append(keys, key)
	}
	return keys, nil
}
