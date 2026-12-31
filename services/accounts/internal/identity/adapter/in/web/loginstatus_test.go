package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSetLoginFollowsSessionCookie(t *testing.T) {
	c := Cookies{Secure: true}
	name := c.SessionName()
	cases := []struct {
		name string
		h    func(w http.ResponseWriter)
		want string
	}{
		{"login writes the session", func(w http.ResponseWriter) { c.SetSession(w, "tok") }, "logged-in"},
		{"logout clears the session", func(w http.ResponseWriter) { c.ClearSession(w) }, "logged-out"},
		{"no cookie, no header", func(w http.ResponseWriter) {}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := SetLogin(name)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				tc.h(w)
				w.WriteHeader(http.StatusNoContent)
			}))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/auth/x", nil))
			if got := rec.Header().Get("Set-Login"); got != tc.want {
				t.Fatalf("Set-Login = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSessionCookieSameSiteFollowsHTTPS(t *testing.T) {
	https := Cookies{Secure: true}
	ck := https.sessionCookie(https.SessionName(), "tok", time.Hour)
	if ck.SameSite != http.SameSiteNoneMode || !ck.Secure || !ck.HttpOnly || ck.Path != "/" {
		t.Fatalf("https session cookie = %+v", ck)
	}
	if https.SessionName() != "__Host-hr_session" {
		t.Fatalf("name = %s", https.SessionName())
	}
	// http（開発）は None を使えない（Secure が要る）ので Lax のまま
	dev := Cookies{}
	ck = dev.sessionCookie(dev.SessionName(), "tok", time.Hour)
	if ck.SameSite != http.SameSiteLaxMode || ck.Secure {
		t.Fatalf("dev session cookie = %+v", ck)
	}
	// 一時のログイン状態の Cookie は、これまでどおり Lax
	if pre := https.cookie(https.PreName(), "x", time.Minute); pre.SameSite != http.SameSiteLaxMode {
		t.Fatalf("pre cookie SameSite = %v", pre.SameSite)
	}
}

func TestResolvesSession(t *testing.T) {
	for path, want := range map[string]bool{"/api/v1/me": true, "/fedcm/accounts": true, "/fedcm/config.json": true,
		"/oauth2/token": false, "/login": false, "/.well-known/web-identity": false} {
		if got := ResolvesSession(path); got != want {
			t.Errorf("ResolvesSession(%s) = %v, want %v", path, got, want)
		}
	}
}
