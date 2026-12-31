package http

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/fumikun/hr/libs/go/rp/auth/app"
)

type fakeStarter struct{ err error }

func (f fakeStarter) StartSignup(context.Context, string) (string, string, error) {
	return "", "", f.err
}

// joinRedirect は、招待コードの登録の入口へ要求を送り、戻り先（Location）を返す。
func joinRedirect(t *testing.T, h *Handler) (*http.Response, string) {
	t.Helper()
	mux := http.NewServeMux()
	h.Register(mux, func(next http.Handler) http.Handler { return next })
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/join/AB2CD3EF/login", nil))
	res := rec.Result()
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	return res, res.Header.Get("Location")
}

// 使えないコード（期限切れ・取り消し・上限・無い）は、コードを入力する画面へ戻す（コードは URL に残さない）。Cookie は付けない。
func TestJoinLoginUnusableLinkGoesBackToItsPage(t *testing.T) {
	h := &Handler{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Signup: fakeStarter{err: app.ErrSignupUnusable}}
	res, loc := joinRedirect(t, h)
	if res.StatusCode != http.StatusFound || loc != "/join?error=unusable" {
		t.Fatalf("status=%d location=%q", res.StatusCode, loc)
	}
	if len(res.Cookies()) != 0 {
		t.Fatalf("使えないコードで Cookie を付けた: %v", res.Cookies())
	}
}

// 登録を始められない（Kosensai ID に届かないなど）は、画面に unavailable を出す。
func TestJoinLoginFailureShowsUnavailable(t *testing.T) {
	h := &Handler{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Signup: fakeStarter{err: errors.New("db down")}}
	if _, loc := joinRedirect(t, h); loc != "/join?error=unavailable" {
		t.Fatalf("location=%q", loc)
	}
}

// 登録の受け口が設定されていなければ、登録は始まらない（画面に unavailable）。
func TestJoinLoginWithoutSignupIsUnavailable(t *testing.T) {
	h := &Handler{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if _, loc := joinRedirect(t, h); loc != "/join?error=unavailable" {
		t.Fatalf("location=%q", loc)
	}
}
