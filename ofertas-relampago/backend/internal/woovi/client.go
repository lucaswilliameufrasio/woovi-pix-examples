package woovi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	maxResponseBytes = 1 << 20
	requestTimeout   = 10 * time.Second
)

type ChargeStatus string

const (
	ChargeActive    ChargeStatus = "ACTIVE"
	ChargeCompleted ChargeStatus = "COMPLETED"
	ChargeExpired   ChargeStatus = "EXPIRED"
)

type Charge struct {
	CorrelationID string
	Value         int64
	Status        ChargeStatus
	BRCode        string
	ExpiresAt     time.Time
}

// Client speaks only the documented Woovi charge API. It deliberately does
// not retry create requests: their outcome may be uncertain after a timeout.
type Client struct {
	appID  string
	base   *url.URL
	client *http.Client
}

func NewClient(appID, baseURL string, client *http.Client) (*Client, error) {
	if appID == "" || len(appID) > 4096 || strings.TrimSpace(appID) != appID {
		return nil, errors.New("invalid Woovi AppID")
	}
	if baseURL == "" {
		baseURL = "https://api.woovi.com"
	}
	base, err := url.Parse(baseURL)
	if err != nil || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" || (base.Path != "" && base.Path != "/") {
		return nil, errors.New("invalid Woovi API base URL")
	}
	if !allowedAPIBase(base) {
		return nil, errors.New("woovi API base URL must be an official HTTPS endpoint or loopback HTTP")
	}
	if client == nil {
		client = &http.Client{}
	}
	safeClient := *client
	safeClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &Client{appID: appID, base: base, client: &safeClient}, nil
}

func allowedAPIBase(base *url.URL) bool {
	host := strings.ToLower(base.Hostname())
	if base.Scheme == "https" {
		if base.Port() != "" && base.Port() != "443" {
			return false
		}
		return host == "api.woovi.com" || host == "api.woovi-sandbox.com"
	}
	if base.Scheme != "http" {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (c *Client) CloseIdleConnections() {
	c.client.CloseIdleConnections()
}

func (c *Client) CreateCharge(ctx context.Context, correlationID string, value int64) (Charge, error) {
	if !validCorrelationID(correlationID) || value <= 0 {
		return Charge{}, errors.New("invalid charge correlationID or value")
	}
	body, err := json.Marshal(struct {
		CorrelationID string `json:"correlationID"`
		Value         int64  `json:"value"`
	}{CorrelationID: correlationID, Value: value})
	if err != nil {
		return Charge{}, fmt.Errorf("encode Woovi charge request: %w", err)
	}
	endpoint := c.endpoint("/api/v1/charge")
	responseBody, statusCode, err := c.request(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return Charge{}, err
	}
	if statusCode < http.StatusOK || statusCode >= http.StatusMultipleChoices {
		return Charge{}, fmt.Errorf("woovi charge request returned HTTP %d; reconcile correlationID before any retry", statusCode)
	}
	charge, err := decodeCharge(responseBody)
	if err != nil {
		return Charge{}, fmt.Errorf("decode Woovi charge response: %w", err)
	}
	if charge.CorrelationID != correlationID || charge.Value != value {
		return Charge{}, errors.New("woovi charge response does not match the reserved correlationID and value")
	}
	if charge.Status == ChargeActive && charge.BRCode == "" {
		return Charge{}, errors.New("woovi active charge response is missing brCode")
	}
	return charge, nil
}

// GetCharge is the only safe recovery operation after an ambiguous create
// outcome. The official API accepts a charge ID or correlationID in {id}.
func (c *Client) GetCharge(ctx context.Context, correlationID string) (Charge, error) {
	if !validCorrelationID(correlationID) {
		return Charge{}, errors.New("invalid charge correlationID")
	}
	endpoint := c.endpoint("/api/v1/charge/" + correlationID)
	endpoint.RawPath = "/api/v1/charge/" + url.PathEscape(correlationID)
	responseBody, statusCode, err := c.request(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Charge{}, err
	}
	if statusCode < http.StatusOK || statusCode >= http.StatusMultipleChoices {
		return Charge{}, fmt.Errorf("woovi charge lookup returned HTTP %d", statusCode)
	}
	charge, err := decodeCharge(responseBody)
	if err != nil {
		return Charge{}, fmt.Errorf("decode Woovi charge lookup response: %w", err)
	}
	if charge.CorrelationID != correlationID {
		return Charge{}, errors.New("woovi charge lookup returned a different correlationID")
	}
	return charge, nil
}

func validCorrelationID(value string) bool {
	return value != "" && len(value) <= 128 && strings.TrimSpace(value) == value
}

func (c *Client) endpoint(path string) *url.URL {
	endpoint := *c.base
	endpoint.Path = path
	endpoint.RawPath = ""
	return &endpoint
}

func (c *Client) request(ctx context.Context, method string, endpoint *url.URL, body []byte) ([]byte, int, error) {
	requestCtx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, method, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return nil, 0, fmt.Errorf("build Woovi %s request: %w", method, err)
	}
	request.Header.Set("Authorization", c.appID)
	request.Header.Set("Accept", "application/json")
	if method == http.MethodPost {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.client.Do(request)
	if err != nil {
		return nil, 0, fmt.Errorf("woovi %s request failed; reconcile the existing correlationID before retrying: %w", method, err)
	}
	defer func() {
		_ = response.Body.Close()
	}()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return nil, response.StatusCode, fmt.Errorf("read Woovi %s response: %w", method, err)
	}
	if len(responseBody) > maxResponseBytes {
		return nil, response.StatusCode, errors.New("woovi response exceeds size limit")
	}
	return responseBody, response.StatusCode, nil
}

func decodeCharge(body []byte) (Charge, error) {
	var response struct {
		Charge struct {
			CorrelationID string `json:"correlationID"`
			Value         int64  `json:"value"`
			Status        string `json:"status"`
			BRCode        string `json:"brCode"`
			ExpiresDate   string `json:"expiresDate"`
		} `json:"charge"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	if err := decoder.Decode(&response); err != nil {
		return Charge{}, err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil {
			return Charge{}, errors.New("response contains multiple JSON values")
		}
		return Charge{}, err
	}
	status := ChargeStatus(response.Charge.Status)
	if response.Charge.CorrelationID == "" || response.Charge.Value <= 0 || !validChargeStatus(status) {
		return Charge{}, errors.New("response is missing a valid correlationID, value, or status")
	}
	expiresAt, err := time.Parse(time.RFC3339Nano, response.Charge.ExpiresDate)
	if err != nil {
		return Charge{}, errors.New("response has an invalid expiresDate")
	}
	return Charge{
		CorrelationID: response.Charge.CorrelationID,
		Value:         response.Charge.Value,
		Status:        status,
		BRCode:        response.Charge.BRCode,
		ExpiresAt:     expiresAt.UTC(),
	}, nil
}

func validChargeStatus(status ChargeStatus) bool {
	return status == ChargeActive || status == ChargeCompleted || status == ChargeExpired
}
