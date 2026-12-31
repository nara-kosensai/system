package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// どの口のミドルウェアでも、ページ・ファイル・エラーのすべての応答に noindex が付く（19-FR-16）。
func TestEveryResponseIsNoIndex(t *testing.T) {
	for name, mw := range map[string]Middleware{
		"既定":       SecurityHeaders(),
		"別オリジンつき":  SecurityHeadersWithOrigins(CSPOrigins{Img: []string{"https://files.example"}}),
		"口ごとの CSP": SecurityHeadersWithCSP("default-src 'self'"),
	} {
		for _, status := range []int{http.StatusOK, http.StatusFound, http.StatusNotFound} {
			rec := httptest.NewRecorder()
			mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })).
				ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
			if got := rec.Header().Values("X-Robots-Tag"); len(got) != 1 || got[0] != "noindex" {
				t.Errorf("%s %d: X-Robots-Tag = %q", name, status, got)
			}
		}
	}
}
