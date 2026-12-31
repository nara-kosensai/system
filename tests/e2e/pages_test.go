package e2e

import (
	"net/http"
	"strings"
	"testing"
)

// Kosensai ID の画面（人がログインする口）が、実際のプロセスで配られるか。
// KOS のログインは、ここの /login に送られる。画面の中身（JavaScript）は、ブラウザがないので見ない。
func TestKosensaiIDPagesAreServed(t *testing.T) {
	s := setupStack(t)

	for _, p := range []string{
		"/login",
		"/login/second-factor",
		"/logged-out",
		"/settings",
		"/consent?id=5b0c2a2e-8d4f-4f0a-9c55-1e2f3a4b5c6d",
		"/saml/continue?p=5b0c2a2e-8d4f-4f0a-9c55-1e2f3a4b5c6d",
	} {
		resp, body := doRequest(t, http.MethodGet, s.accBase+p, nil, nil, nil)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s: %d", p, resp.StatusCode)
			continue
		}
		if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("GET %s: Content-Type %q", p, ct)
		}
		if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
			t.Errorf("GET %s: Cache-Control %q", p, cc)
		}
		if !strings.Contains(string(body), `<html lang="ja">`) {
			t.Errorf("GET %s: 日本語の画面ではない", p)
		}
		if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
			t.Errorf("GET %s: CSP %q", p, csp)
		}
	}

	resp, body := doRequest(t, http.MethodGet, s.accBase+"/ui/lib.js", nil, nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "javascript") || len(body) == 0 {
		t.Errorf("GET /ui/lib.js: %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if resp, _ := doRequest(t, http.MethodGet, s.accBase+"/ui/none.js", nil, nil, nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("GET /ui/none.js: %d（404 のはず）", resp.StatusCode)
	}
}
