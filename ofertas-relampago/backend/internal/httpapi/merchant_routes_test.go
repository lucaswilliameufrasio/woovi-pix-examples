package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMerchantAndWebhookRoutesAreDisabledWithoutExplicitConfiguration(t *testing.T) {
	t.Setenv("DEMO_MODE", "true")
	handler := (API{}).Handler()
	for _, route := range []struct {
		method string
		path   string
	}{
		{method: http.MethodPost, path: "/v1/customer/orders/order-a/pix-checkout"},
		{method: http.MethodPost, path: "/v1/webhooks/woovi"},
	} {
		t.Run(route.path, func(t *testing.T) {
			request := httptest.NewRequest(route.method, route.path, nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusNotFound {
				t.Fatalf("unconfigured route returned HTTP %d", response.Code)
			}
		})
	}
}
