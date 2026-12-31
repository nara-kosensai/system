package app

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fumikun/hr/libs/go/platform/ratelimit"
	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
)

// レート制限の配線（SPEC-19 3-4）: ログインは 10回/分（IP）。超えたら 429 と Retry-After。
// メールの宛先で数える OTP は、本文を読んでも、後の処理は同じ本文を受け取る。
func TestRateLimitMiddleware(t *testing.T) {
	pool := testdb.New(t, true)
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	l := &ratelimit.Limiter{R: tx.NewRunner(pool), Now: func() time.Time { return now }}
	var got string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = string(b)
		w.WriteHeader(http.StatusOK)
	})
	h := RateLimit(l, slog.Default(), 0)(next)

	for i := 0; i < 10; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/passkey/options", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d: code %d", i+1, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/passkey/options", nil))
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("11th request: code %d, Retry-After %q", rec.Code, rec.Header().Get("Retry-After"))
	}

	// メールの宛先は本文から読み、後の処理に本文を戻す
	body := `{"email":"Someone@Example.test"}`
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/email-otp", strings.NewReader(body)))
	if rec.Code != http.StatusOK || got != body {
		t.Fatalf("email-otp: code %d, body %q", rec.Code, got)
	}
	// 同じ宛先は 3回/10分まで
	for i := 0; i < 2; i++ {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/email-otp", strings.NewReader(body)))
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/auth/email-otp", strings.NewReader(body)))
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("4th email to the same address: code %d", rec.Code)
	}
}

// 規則の対応（3-4）: 認証・招待の上限は、対象のパスだけに当てはまる。
func TestRateChecksPaths(t *testing.T) {
	cases := []struct {
		method, path string
		want         string
	}{
		{http.MethodPost, "/api/v1/auth/passkey/verify", "login"},
		{http.MethodPost, "/api/v1/auth/second-factor/totp", "totp-verify"},
		{http.MethodGet, "/api/v1/join/abc", "join"},
		{http.MethodPost, "/api/v1/me/invite-code", "invite-code"},
		{http.MethodGet, "/api/v1/me", "api"},
	}
	for _, c := range cases {
		checks := rateChecks(httptestRequest(c.method, c.path), "203.0.113.5")
		if checks[0].rule.Name != c.want && checks[len(checks)-1].rule.Name != c.want {
			t.Errorf("%s %s: rules %v, want %s", c.method, c.path, checks, c.want)
		}
	}
}

func httptestRequest(method, path string) *http.Request {
	return httptest.NewRequest(method, path, nil)
}
