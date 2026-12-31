package client

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// fakeAccounts は accounts の discovery・token・内部 API の代わり。どの scope の token で何が呼ばれたかを記録する。
type fakeAccounts struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	tokens []string // 発行した token の scope
	calls  []string // "METHOD path scope" と body
	bodies []string
	status map[string]int // "METHOD path" → 返す状態（既定 204）
}

func newFakeAccounts(t *testing.T) *fakeAccounts {
	t.Helper()
	f := &fakeAccounts{t: t, status: map[string]int{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"issuer": f.srv.URL, "token_endpoint": f.srv.URL + "/oauth2/token"})
	})
	mux.HandleFunc("/oauth2/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		scope := r.PostForm.Get("scope")
		f.mu.Lock()
		f.tokens = append(f.tokens, scope)
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok-" + scope, "expires_in": 3600, "token_type": "Bearer"})
	})
	mux.HandleFunc("/api/v1/", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		key := r.Method + " " + r.URL.Path
		f.mu.Lock()
		f.calls = append(f.calls, key+" auth="+r.Header.Get("Authorization"))
		f.bodies = append(f.bodies, string(b))
		code := f.status[key]
		f.mu.Unlock()
		if code == 0 {
			code = http.StatusNoContent
		}
		if code == http.StatusOK {
			_, _ = w.Write([]byte(`[{"id":"` + uuid.NewString() + `","loginId":"10001","entitlementId":null,"personId":"p","result":"ok","reason":"","sessionId":null,"at":"2026-01-01T00:00:00Z"}]`))
			return
		}
		w.WriteHeader(code)
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func newTestClient(t *testing.T, f *fakeAccounts) *Client {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return New(Config{Issuer: f.srv.URL, ClientID: "hr-svc", Key: key, KeyID: "k1", HTTP: f.srv.Client()})
}

// TestWithdrawAccountMapsNotFound は、退会の 404 が ErrNotFound になり（呼び出し側が退会済みとして扱える）、
// 5xx は ErrUnavailable（再試行させる）になることを確かめる。
func TestWithdrawAccountMapsNotFound(t *testing.T) {
	f := newFakeAccounts(t)
	c := newTestClient(t, f)
	id := uuid.New()
	key := "POST /api/v1/internal/accounts/" + id.String() + "/withdraw"

	f.mu.Lock()
	f.status[key] = http.StatusNoContent
	f.mu.Unlock()
	if err := c.WithdrawAccount(context.Background(), id); err != nil {
		t.Fatalf("204: %v", err)
	}
	f.mu.Lock()
	f.status[key] = http.StatusNotFound
	f.mu.Unlock()
	if err := c.WithdrawAccount(context.Background(), id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("404: %v", err)
	}
	f.mu.Lock()
	f.status[key] = http.StatusServiceUnavailable
	f.mu.Unlock()
	if err := c.WithdrawAccount(context.Background(), id); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("503: %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, tok := range f.tokens {
		if tok != ScopeProvision {
			t.Fatalf("withdraw must use the provision scope, got %q", tok)
		}
	}
}

// TestSignupTicketClaims は、登録チケットの形（KOS との契約 4）を、KOS の公開鍵で検査する:
// ES256・kid・iss = sub = クライアント・aud = 発行者・exp は15分以内・jti・invite。
