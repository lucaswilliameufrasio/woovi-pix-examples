package woovi

import "testing"

func TestDecodeWebhookEventExtractsOnlySettlementFields(t *testing.T) {
	body := []byte(`{"event":"OPENPIX:CHARGE_COMPLETED","charge":{"correlationID":"correlation-123","value":2500,"status":"COMPLETED"},"pix":{"status":"CONFIRMED"},"customer":{"email":"ignored@example.test"}}`)
	event, err := DecodeWebhookEvent(body)
	if err != nil {
		t.Fatal(err)
	}
	if event.Event != EventChargeCompleted || event.CorrelationID != "correlation-123" || event.Value != 2500 || event.ChargeStatus != string(ChargeCompleted) || event.PixStatus != PixStatusConfirmed {
		t.Fatalf("event = %#v", event)
	}
}

func TestDecodeWebhookEventRejectsMalformedAndMultipleBodies(t *testing.T) {
	for _, body := range [][]byte{
		nil,
		[]byte(`{`),
		[]byte(`{"event":"fixture"} {}`),
	} {
		if _, err := DecodeWebhookEvent(body); err == nil {
			t.Errorf("DecodeWebhookEvent(%q) unexpectedly succeeded", body)
		}
	}
}
