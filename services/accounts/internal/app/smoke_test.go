package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/fumikun/hr/services/accounts/internal/config"
)

// HTTP の煙試験: 組み立てた全体（ミドルウェア・認可・OpenAPI の応答）が、基本の振る舞いをするか。
// TEST_DATABASE_URL が必要（DB は使わない操作だけを叩く）。
func TestHTTPSmoke(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	const origin = "http://accounts.example.test"
	env := map[string]string{
		"ACCOUNTS_DATABASE_URL": dsn,
		"ID_PUBLIC_ORIGIN":      origin,
		"APP_ENV":               "development",
	}
	cfg, err := config.Load(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv, cleanup, err := Build(context.Background(), cfg, log, "test-version")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	ts := httptest.NewServer(srv.Handler)
	defer ts.Close()

	get := func(path string, hdr map[string]string) (*http.Response, string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}

	if res, _ := get("/healthz", nil); res.StatusCode != http.StatusOK {
		t.Fatalf("healthz: %d", res.StatusCode)
	}
	if res, body := get("/api/v1/meta", nil); res.StatusCode != http.StatusOK || !strings.Contains(body, "test-version") {
		t.Fatalf("meta: %d %s", res.StatusCode, body)
	}
	if res, _ := get("/api/v1/me", nil); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("未ログインの me: %d（401 のはず）", res.StatusCode)
	}
	// 別の Origin からの要求は通さない（SameOrigin。ID_PUBLIC_ORIGIN と一致しない）
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/auth/logout", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example.test")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("別の Origin の要求: %d（403 のはず）", res.StatusCode)
	}
}
