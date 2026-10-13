package woovi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

const (
	EventChargeCompleted = "OPENPIX:CHARGE_COMPLETED"
	EventChargeExpired   = "OPENPIX:CHARGE_EXPIRED"
	PixStatusConfirmed   = "CONFIRMED"
)

type WebhookEvent struct {
	Event         string
	CorrelationID string
	Value         int64
	ChargeStatus  string
	PixStatus     string
}

func DecodeWebhookEvent(body []byte) (WebhookEvent, error) {
	if len(body) == 0 || len(body) > maxWebhookBodyBytes {
		return WebhookEvent{}, errors.New("webhook body is empty or too large")
	}
	var decoded struct {
		Event  string `json:"event"`
		Charge struct {
			CorrelationID string `json:"correlationID"`
			Value         int64  `json:"value"`
			Status        string `json:"status"`
		} `json:"charge"`
		Pix struct {
			Status string `json:"status"`
		} `json:"pix"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	if err := decoder.Decode(&decoded); err != nil {
		return WebhookEvent{}, err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil {
			return WebhookEvent{}, errors.New("webhook contains multiple JSON values")
		}
		return WebhookEvent{}, err
	}
	return WebhookEvent{
		Event:         decoded.Event,
		CorrelationID: decoded.Charge.CorrelationID,
		Value:         decoded.Charge.Value,
		ChargeStatus:  decoded.Charge.Status,
		PixStatus:     decoded.Pix.Status,
	}, nil
}
