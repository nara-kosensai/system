package app_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/rp/session"
	"github.com/fumikun/hr/services/system/internal/app"
)

// buddycomLegacyKey は移行前の BUDDYCOM_ENC_KEY（0〜31）。試験の旧い暗号文を作った鍵と同じ。
var buddycomLegacyKey = func() []byte {
	b := make([]byte, 32)
	for i := range b {
		b[i] = byte(i)
	}
	return b
}()

func goAuthServer(t *testing.T) (*httptest.Server, func(sql string, args ...any)) {
	t.Helper()
	ts, exec, _ := goAuthServerOpts(t, false)
	return ts, exec
}

// goAuthServerOpts は goAuthServer と同じ。runWorkers が真なら、サーバーの定期の仕事（変更の通知の LISTEN など）も動かす。
// 使い捨てのデータベースのプールも返す（表を読むテストで使う）。
func goAuthServerOpts(t *testing.T, runWorkers bool) (*httptest.Server, func(sql string, args ...any), *pgxpool.Pool) {
	t.Helper()
	return goAuthServerEnv(t, runWorkers, nil)
}

// goAuthServerEnv は goAuthServerOpts と同じで、既定の環境変数に extra を重ねる（ID_PUBLIC_ORIGIN などの違いを試す）。
func goAuthServerEnv(t *testing.T, runWorkers bool, extra map[string]string) (*httptest.Server, func(sql string, args ...any), *pgxpool.Pool) {
	t.Helper()
	srv, pool := goAuthServerSrv(t, runWorkers, extra)
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	exec := func(sql string, args ...any) {
		if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	return ts, exec, pool
}

// goAuthServerSrv は KOS（と設定があれば POS の口）の Server を作る。ts は作らない（口ごとに作る）。
func goAuthServerSrv(t *testing.T, runWorkers bool, extra map[string]string) (*app.Server, *pgxpool.Pool) {
	t.Helper()
	pool := testdb.New(t, true)
	envs := map[string]string{
		"APP_ENV": "development", "AUTH_DEV_LOGIN": "true", "AUTH_URL": "http://localhost:3001",
		"DATABASE_URL": pool.Config().ConnString(),
		// Buddycom（16-FR-11）。新しい形の鍵と、旧い形の鍵（BUDDYCOM_ENC_KEY）
		"ENC_KEYS_BUDDYCOM": "k1:" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)),
		// OpenID Connect の署名鍵（ENC_KEYS_OIDC。06-FR-53）
		"ENC_KEYS_OIDC": "k1:" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x44}, 32)),
		// 要配慮の情報（口座番号など。PurposeSensitive）
		"ENC_KEYS_SENSITIVE": "k1:" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x55}, 32)),
		"BUDDYCOM_ENC_KEY":   base64.StdEncoding.EncodeToString(buddycomLegacyKey),
	}
	for k, v := range extra {
		envs[k] = v
	}
	cfg, err := config.Load(func(k string) string {
		if strings.HasPrefix(k, "VOTES_") {
			return os.Getenv(k)
		}
		return envs[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg.Addr = "127.0.0.1:0"
	srv, cleanup, err := app.InitializeServer(context.Background(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	if runWorkers {
		wctx, stop := context.WithCancel(context.Background())
		t.Cleanup(stop)
		for _, w := range srv.Workers {
			go w(wctx)
		}
	}
	return srv, pool
}

type client struct {
	t  *testing.T
	ts *httptest.Server
	c  *http.Client
}

func newClient(t *testing.T, ts *httptest.Server) *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: t, ts: ts, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (c *client) do(method, path string, body any) (*http.Response, map[string]any) {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.ts.URL+path, rd)
	req.Header.Set("Content-Type", "application/json")
	if method != http.MethodGet {
		req.Header.Set("Origin", "http://localhost:3001")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	res, err := c.c.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return res, m
}

// setCookie は client の Cookie の箱に、その口のための Cookie を入れる。
func setCookie(t *testing.T, c *client, base, name, value string) {
	t.Helper()
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	if c.c.Jar == nil {
		c.c.Jar, _ = cookiejar.New(nil)
	}
	c.c.Jar.SetCookies(u, []*http.Cookie{{Name: name, Value: value, Path: "/"}})
}

// sessionFor は realm の口のセッションを作り、その Cookie の値（トークン）を返す。
func sessionFor(t *testing.T, pool *pgxpool.Pool, personID, realm string) string {
	t.Helper()
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	tok := base64.RawURLEncoding.EncodeToString(raw)
	if _, err := pool.Exec(t.Context(), `INSERT INTO session (id, token_hash, person_id, amr, aal, auth_time, factor_times, created_at, last_seen_at, expires_at, realm)
VALUES ($1, $2, $3, ARRAY['pwd']::text[], 'aal1', now(), '{}'::jsonb, now(), now(), now() + interval '1 day', $4)`,
		uuid.New(), session.HashToken(tok), personID, realm); err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestGoAuthHTTP(t *testing.T) {
	ts, exec := goAuthServer(t)
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('member@example.test', '部員', now() - interval '1 hour')`)

	anon := newClient(t, ts)
	_, meta := anon.do("GET", "/api/v1/meta", nil)
	feats, _ := json.Marshal(meta["features"])
	if !strings.Contains(string(feats), `"auth:go"`) || !strings.Contains(string(feats), `"auth:dev-login"`) || strings.Contains(string(feats), "auth:microsoft") {
		t.Fatalf("features: %s", feats)
	}
	if res, p := anon.do("GET", "/api/v1/me", nil); res.StatusCode != 401 || p["type"] != "https://hr.nara-kosensai.com/problems/unauthorized" {
		t.Fatalf("anon me: %d %v", res.StatusCode, p)
	}
	// 別のサイトからのログインは受け付けない
	req, _ := http.NewRequest("POST", ts.URL+"/api/v1/auth/dev-login", strings.NewReader(`{"email":"admin@example.test"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	if res, _ := http.DefaultClient.Do(req); res.StatusCode != 403 {
		t.Fatalf("cross-site login: %d", res.StatusCode)
	}

	admin := newClient(t, ts)
	res, me := admin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "admin@example.test"})
	if res.StatusCode != 200 || me["isAdmin"] != true {
		t.Fatalf("dev login: %d %v", res.StatusCode, me)
	}
	sc := res.Header.Get("Set-Cookie")
	if !strings.Contains(sc, "hr_session=") || !strings.Contains(sc, "HttpOnly") || !strings.Contains(sc, "SameSite=Lax") {
		t.Fatalf("cookie: %s", sc)
	}
	if res, _ := admin.do("GET", "/api/v1/me", nil); res.StatusCode != 200 {
		t.Fatalf("me: %d", res.StatusCode)
	}

	member := newClient(t, ts)
	_, mme := member.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "member@example.test"})
	if res, p := member.do("POST", "/api/v1/admin/people/"+mme["id"].(string)+"/suspend", nil); res.StatusCode != 403 {
		t.Fatalf("member suspends: %d %v", res.StatusCode, p)
	}
	// 管理者が停止すると、部員のセッションは即時に無効になる
	if res, p := admin.do("POST", "/api/v1/admin/people/"+mme["id"].(string)+"/suspend", nil); res.StatusCode != http.StatusNoContent {
		t.Fatalf("suspend: %d %v", res.StatusCode, p)
	}
	if res, _ := member.do("GET", "/api/v1/me", nil); res.StatusCode != 401 {
		t.Fatalf("suspended me: %d", res.StatusCode)
	}

	// セッションの一覧と、ログアウト
	_, _ = admin.do("GET", "/api/v1/me/sessions", nil)
	// ログアウトは KOS のセッションを終えて、ログインの画面へ戻す（Kosensai ID のセッションでなければ id_token_hint はない）
	if res, _ := admin.do("POST", "/api/v1/auth/logout", nil); res.StatusCode != 303 {
		t.Fatalf("logout: %d", res.StatusCode)
	}
	if res, _ := admin.do("GET", "/api/v1/me", nil); res.StatusCode != 401 {
		t.Fatalf("after logout: %d", res.StatusCode)
	}
}

func TestStepUpHeader(t *testing.T) {
	ts, exec := goAuthServer(t)
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('member@example.test', '部員', now() - interval '1 hour')`)
	admin := newClient(t, ts)
	admin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "admin@example.test"})
	member := newClient(t, ts)
	_, mme := member.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "member@example.test"})
	// ログインから16分たったことにする
	exec(`UPDATE session SET factor_times = jsonb_build_object('dev', now() - interval '16 minutes')`)
	res, p := admin.do("POST", "/api/v1/admin/people/"+mme["id"].(string)+"/suspend", nil)
	if res.StatusCode != 401 || p["type"] != "https://hr.nara-kosensai.com/problems/step-up-required" ||
		!strings.Contains(res.Header.Get("WWW-Authenticate"), "max_age=900") {
		t.Fatalf("step-up: %d %v %s", res.StatusCode, p, res.Header.Get("WWW-Authenticate"))
	}
}

// 旧 URL のまま Go が得票数・カタログを返す。認可は管理者・ログイン中、失敗は旧 Hono と同じ {error}。
func TestVotesAndCatalogInGo(t *testing.T) {
	vs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/admin/votes":
			_, _ = w.Write([]byte(`{"shops":[{"id":"s1","votes":2}],"exhibitions":[],"shop_voters":1,"exhibition_voters":0}`))
		case "/c/vote-candidates.json":
			_, _ = w.Write([]byte(`{"shops":[{"id":"s1","name":"たこ焼き","location":"A"}],"exhibitions":[]}`))
		case "/c/catalog.json":
			_, _ = w.Write([]byte(`{"shops":[{"id":"s1","name":"たこ焼き"}],"exhibitions":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(vs.Close)
	t.Setenv("VOTES_API_URL", vs.URL)
	t.Setenv("VOTES_API_TOKEN", "tok")
	t.Setenv("VOTES_CANDIDATES_URL", vs.URL+"/c/vote-candidates.json")
	ts, exec := goAuthServer(t)
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('member@example.test', '部員', now() - interval '1 hour')`)

	anon := newClient(t, ts)
	if res, _ := anon.do("GET", "/api/admin/votes", nil); res.StatusCode != 401 {
		t.Fatalf("anon votes: %d", res.StatusCode)
	}
	member := newClient(t, ts)
	member.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "member@example.test"})
	if res, _ := member.do("GET", "/api/admin/votes", nil); res.StatusCode != 403 {
		t.Fatalf("member votes: %d", res.StatusCode)
	}
	res, c := member.do("GET", "/api/app/catalog", nil)
	if res.StatusCode != 200 || len(c["shops"].([]any)) != 1 || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("member catalog: %d %v", res.StatusCode, c)
	}
	admin := newClient(t, ts)
	admin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "admin@example.test"})
	res, v := admin.do("GET", "/api/admin/votes", nil)
	shops, _ := v["shops"].([]any)
	if res.StatusCode != 200 || len(shops) != 1 || shops[0].(map[string]any)["rank"] != float64(1) || v["shopVoters"] != float64(1) {
		t.Fatalf("admin votes: %d %v", res.StatusCode, v)
	}
}
