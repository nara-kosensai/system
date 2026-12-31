package httpx

import (
	"net/http"
	"strings"
	"testing"
)

// 別オリジンを足すと、img-src・frame-src・connect-src に入る。何も足さなければ今の CSP のまま。
func TestCSPOriginsAreAddedOnlyWhenGiven(t *testing.T) {
	plain := http.Header{}
	ApplySecurityHeaders(plain)
	if strings.Contains(plain.Get("Content-Security-Policy"), "frame-src") || strings.Contains(plain.Get("Content-Security-Policy"), "connect-src") {
		t.Fatalf("no extra origins should not add directives: %s", plain.Get("Content-Security-Policy"))
	}
	h := http.Header{}
	ApplySecurityHeadersWithOrigins(h, CSPOrigins{
		Img:     []string{"https://files.nara-kosensai.com"},
		Frame:   []string{"https://files.nara-kosensai.com"},
		Connect: []string{"https://acc.r2.cloudflarestorage.com", "https://acc.r2.cloudflarestorage.com"},
	})
	enf := h.Get("Content-Security-Policy")
	for _, want := range []string{
		"img-src 'self' data: blob: https://files.nara-kosensai.com",
		"frame-src 'self' https://files.nara-kosensai.com",
		"connect-src 'self' https://acc.r2.cloudflarestorage.com",
	} {
		if !strings.Contains(enf, want) {
			t.Errorf("enforced CSP lacks %q: %s", want, enf)
		}
	}
	if strings.Count(enf, "https://acc.r2.cloudflarestorage.com") != 1 {
		t.Errorf("duplicate origin: %s", enf)
	}
	if rep := h.Get("Content-Security-Policy-Report-Only"); !strings.Contains(rep, "connect-src 'self' https://acc.r2.cloudflarestorage.com") {
		t.Errorf("target CSP lacks the R2 origin: %s", rep)
	}
}
