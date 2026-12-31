package httpx

import "testing"

func TestRedactPath(t *testing.T) {
	for in, want := range map[string]string{
		"/api/v1/pos/public/orders/abc":        "/api/v1/pos/public/orders/*",
		"/api/v1/pos/public/orders/abc/events": "/api/v1/pos/public/orders/*/events",
		"/api/v1/pos/shops/x":                  "/api/v1/pos/shops/x",
	} {
		if got := RedactPath(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}
