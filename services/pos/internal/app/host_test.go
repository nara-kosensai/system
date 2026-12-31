package app_test

import (
	"crypto/rand"
	"encoding/base64"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/rp/session"
	"github.com/fumikun/hr/services/pos/internal/app"
	"github.com/fumikun/hr/services/pos/internal/config"
)

// posOrigin は POS の口の origin。試験の client は Origin に localhost:3001 を入れるので、そのまま POS の origin にする。
// KOS の origin（AUTH_URL）は別の名前にして、同じ origin にならないようにする（config の検査）。
const (
	posTestOrigin = "http://localhost:3001"
	hrTestOrigin  = "http://hr.localhost:3000"
)

// posEnv は POS の試験の環境（POS の口・DB・人のログイン）。
type posEnv struct {
	pos  *httptest.Server
	pool *pgxpool.Pool
}

// exec は SQL を流す（試験のデータを作る）。
func (e posEnv) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// signIn は、人（メール）の POS のセッションを c の Cookie に入れる。応答の形は dev-login と同じ（id を持つ）。
func (e posEnv) signIn(t *testing.T, c *client, email string) (*http.Response, map[string]any) {
	t.Helper()
	id := personIDOf(t, e.pool, email)
	setCookie(t, c, e.pos.URL, "pos_session", sessionFor(t, e.pool, id, "pos"))
	return &http.Response{StatusCode: http.StatusOK}, map[string]any{"id": id}
}

// posAuthServer は POS のサーバーを立てる。DB は services/system の移行を当てたもの（共用の DB と同じ形）。
// 人のログインは POS の RP を使わず、代わりに、realm を指定したセッションの行を直接作って、その Cookie を付ける（セッションの realm の振る舞いを試す）。
// RP のログインそのもの（PAR・認可・戻り）は tests/e2e で確かめる。
func posAuthServer(t *testing.T) posEnv { return posAuthServerWith(t, nil) }

// posAuthServerWith は posAuthServer に、追加の設定（環境変数）を足す。
func posAuthServerWith(t *testing.T, extra map[string]string) posEnv {
	t.Helper()
	static := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(static, "index.html"), []byte("<!doctype html><title>POS</title>"), 0o600))
	must(os.WriteFile(filepath.Join(static, "sw.js"), []byte("self.addEventListener('install', () => {})"), 0o600))
	must(os.MkdirAll(filepath.Join(static, "assets"), 0o700))
	must(os.WriteFile(filepath.Join(static, "assets", "app.js"), []byte("console.log(1)"), 0o600))

	pool := testdb.New(t, true)
	env := map[string]string{
		"APP_ENV": "development", "DATABASE_URL": pool.Config().ConnString(),
		"AUTH_URL":          hrTestOrigin,
		"POS_PUBLIC_ORIGIN": posTestOrigin,
		"ACCOUNTS_ISSUER":   "http://localhost:3002",
		"POS_STATIC_DIR":    static,
	}
	for k, v := range extra {
		env[k] = v
	}
	cfg, err := config.Load(func(k string) string { return env[k] })
	must(err)
	srv, cleanup, err := app.Build(t.Context(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	must(err)
	t.Cleanup(cleanup)
	pos := httptest.NewServer(srv.Handler)
	t.Cleanup(pos.Close)
	return posEnv{pos: pos, pool: pool}
}

// stepUp は人の POS のセッションを、直近にパスキーで再認証したものにする（重い操作の前の再認証。21-FR-92）。
func (e posEnv) stepUp(t *testing.T, email string) {
	t.Helper()
	e.exec(t, `UPDATE session SET amr = ARRAY['hwk']::text[], oidc_sid = 'test-sid', oidc_acr = 'aal1', auth_time = now()
WHERE person_id = $1 AND realm = 'pos' AND revoked_at IS NULL`, personIDOf(t, e.pool, email))
}

// personIDOf は人の id（メールで引く。test の users の行は person に写る）。
func personIDOf(t *testing.T, pool *pgxpool.Pool, email string) string {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(t.Context(), `SELECT id FROM person WHERE lower(email) = lower($1)`, email).Scan(&id); err != nil {
		t.Fatalf("人が見つからない %s: %v", email, err)
	}
	return id.String()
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

// rawReq は、リダイレクトを追わずに GET する（Cookie の箱を使う）。
func rawReq(t *testing.T, c *client, base, path string, headers map[string]string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, base+path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := c.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res
}

// TestPOSServesOnlyPOSAPI は、POS の API にログインが要り、KOS の API がこの口にないことを確かめる（SPEC-21 §6・21-FR-90）。
// KOS の口に POS の API がないことは、services/system の試験で確かめる。
func TestPOSServesOnlyPOSAPI(t *testing.T) {
	env := posAuthServer(t)
	env.exec(t, `INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '委員', true)`)
	c := newClient(t, env.pos)
	env.signIn(t, c, "admin@example.test")
	// POS の口では、ログインなしなら 401
	if res := rawReq(t, newClient(t, env.pos), env.pos.URL, "/api/v1/pos/shops", nil); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("POS の口で未ログイン: %d（401 のはず）", res.StatusCode)
	}
	// ログインしていれば、POS の API が通る
	if res := rawReq(t, c, env.pos.URL, "/api/v1/pos/shops", nil); res.StatusCode != http.StatusOK {
		t.Fatalf("POS の口でログイン後の API: %d（200 のはず）", res.StatusCode)
	}
	// KOS の API は POS の口にない（404）
	if res := rawReq(t, c, env.pos.URL, "/api/v1/meta", nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("POS の口の KOS の API: %d（404 のはず）", res.StatusCode)
	}
}

// TestPOSRejectsHRSession は、KOS のセッションを POS で使えないことを確かめる（21-FR-95。逆の向きは services/system の試験）。
func TestPOSRejectsHRSession(t *testing.T) {
	env := posAuthServer(t)
	env.exec(t, `INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '委員', true)`)
	id := personIDOf(t, env.pool, "admin@example.test")
	hrTok := sessionFor(t, env.pool, id, "hr")
	posTok := sessionFor(t, env.pool, id, "pos")
	pos := env.pos

	// KOS のセッションを POS の Cookie に入れても、POS では未ログイン
	c := newClient(t, pos)
	setCookie(t, c, pos.URL, "pos_session", hrTok)
	if res := rawReq(t, c, pos.URL, "/api/v1/pos/shops", nil); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("KOS のセッションが POS で通った: %d", res.StatusCode)
	}
	// 同じ口のセッションなら通る（対照）
	c2 := newClient(t, pos)
	setCookie(t, c2, pos.URL, "pos_session", posTok)
	if res := rawReq(t, c2, pos.URL, "/api/v1/pos/shops", nil); res.StatusCode != http.StatusOK {
		t.Fatalf("POS のセッションが POS で通らない: %d", res.StatusCode)
	}
}

// TestPOSSPAFallbackLoginAndHeaders は、POS の SPA の配信・ログインへの誘導・公開の画面・CSP を確かめる（21-FR-91・94・95）。
func TestPOSSPAFallbackLoginAndHeaders(t *testing.T) {
	env := posAuthServer(t)
	env.exec(t, `INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '委員', true)`)
	pos := env.pos
	c := newClient(t, pos)

	// ログインなしの画面は、店舗側のログインの画面（SPA の /login。next は元の画面）へ送る
	res := rawReq(t, c, pos.URL, "/shops/abc?tab=sales", nil)
	if res.StatusCode != http.StatusFound || !strings.HasPrefix(res.Header.Get("Location"), "/login?next=") {
		t.Fatalf("ログインなしの画面: %d Location=%q", res.StatusCode, res.Header.Get("Location"))
	}
	if loc := res.Header.Get("Location"); !strings.Contains(loc, url.QueryEscape("/shops/abc?tab=sales")) {
		t.Errorf("next が元の画面でない: %q", loc)
	}
	// ログインの画面（SPA）そのものは、ログインなしで開く（送り返しのループにしない）
	if res := rawReq(t, c, pos.URL, "/login?next=%2Fshops%2Fabc", nil); res.StatusCode != http.StatusOK {
		t.Errorf("/login: %d（ログインなしで開けるはず）", res.StatusCode)
	}
	// 来場者の画面と端末の画面は、ログインなしで開く。ファイルも同じ
	for _, p := range []string{"/m/abc", "/device", "/sw.js", "/assets/app.js"} {
		if res := rawReq(t, c, pos.URL, p, nil); res.StatusCode != http.StatusOK {
			t.Errorf("%s: %d（ログインなしで開けるはず）", p, res.StatusCode)
		}
	}
	// 知らない API は JSON の 404（SPA に落とさない）
	if res := rawReq(t, c, pos.URL, "/api/nope", nil); res.StatusCode != http.StatusNotFound || res.Header.Get("Content-Type") != "application/problem+json" {
		t.Errorf("/api/nope: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	// ログインしていれば、画面は index.html（SPA の戻り）
	env.signIn(t, c, "admin@example.test")
	if res := rawReq(t, c, pos.URL, "/shops/abc", nil); res.StatusCode != http.StatusOK {
		t.Fatalf("ログイン後の画面: %d", res.StatusCode)
	}
	// CSP は POS の口の値（KOS の CSP と違う）。Report-Only は付けない
	res = rawReq(t, c, pos.URL, "/m/abc", nil)
	csp := res.Header.Get("Content-Security-Policy")
	for _, want := range []string{"script-src 'self'", "connect-src 'self' http://localhost:3002", "manifest-src 'self'", "worker-src 'self'", "form-action 'self' http://localhost:3002"} {
		if !strings.Contains(csp, want) {
			t.Errorf("POS の CSP に %q がない: %s", want, csp)
		}
	}
	if strings.Contains(csp, "report-uri") || res.Header.Get("Content-Security-Policy-Report-Only") != "" {
		t.Errorf("POS の CSP に KOS の報告の指令が混ざっている: %s", csp)
	}
	if res.Header.Get("X-Frame-Options") != "DENY" {
		t.Errorf("X-Frame-Options: %q", res.Header.Get("X-Frame-Options"))
	}
	// ログインの失敗は、理由を出す画面（403）。SPA には戻さない（ログインへの往復を作らない）
	res = rawReq(t, c, pos.URL, "/auth/error?error=not-invited", nil)
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("/auth/error: %d（403 のはず）", res.StatusCode)
	}
}

// TestPOSLogoutEndsPOSSession は、POS のログアウトが POS のセッションだけを終え、別の口（KOS の Origin）からは受けないことを確かめる。
// セッションに ID トークンがないので、Kosensai ID の end_session の URL は作らず、POS の / へ戻る。
func TestPOSLogoutEndsPOSSession(t *testing.T) {
	env := posAuthServer(t)
	env.exec(t, `INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '委員', true)`)
	c := newClient(t, env.pos)
	env.signIn(t, c, "admin@example.test")
	if res := rawReq(t, c, env.pos.URL, "/api/v1/pos/shops", nil); res.StatusCode != http.StatusOK {
		t.Fatalf("前提のログイン: %d", res.StatusCode)
	}
	// KOS の Origin からの POST は、CSRF の検査で止まる（同じ origin の検査は口ごと）
	req, _ := http.NewRequest(http.MethodPost, env.pos.URL+"/api/v1/auth/logout", nil)
	req.Header.Set("Origin", hrTestOrigin)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	res, err := c.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("別の origin からのログアウト: %d（403 のはず）", res.StatusCode)
	}
	// POS の Origin からのログアウトは、セッションを終えて / へ戻る
	req, _ = http.NewRequest(http.MethodPost, env.pos.URL+"/api/v1/auth/logout", nil)
	req.Header.Set("Origin", posTestOrigin)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	noFollow := *c.c
	noFollow.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err = noFollow.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/" {
		t.Fatalf("ログアウトの戻り: %d Location=%q", res.StatusCode, res.Header.Get("Location"))
	}
	if res := rawReq(t, c, env.pos.URL, "/api/v1/pos/shops", nil); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("ログアウトのあとも POS の API が通る: %d", res.StatusCode)
	}
}

// TestReadyz は、DB の移行が POS の要る番号まで適用済みなら ready、足りなければ ready でないことを確かめる。
func TestReadyz(t *testing.T) {
	env := posAuthServer(t)
	c := newClient(t, env.pos)
	for _, p := range []string{"/healthz", "/readyz"} {
		if res := rawReq(t, c, env.pos.URL, p, nil); res.StatusCode != http.StatusOK {
			t.Errorf("%s: %d", p, res.StatusCode)
		}
	}
	env.exec(t, `DELETE FROM goose_db_version WHERE version_id > 87`)
	if res := rawReq(t, c, env.pos.URL, "/readyz", nil); res.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("移行が足りないのに ready: %d", res.StatusCode)
	}
}

// TestSuspendedPersonIsSignedOut は、KOS で停止した人の POS のセッションが、すぐ使えなくなることを確かめる（03-FR-03）。
func TestSuspendedPersonIsSignedOut(t *testing.T) {
	env := posAuthServer(t)
	env.exec(t, `INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '委員', true)`)
	c := newClient(t, env.pos)
	env.signIn(t, c, "admin@example.test")
	if res := rawReq(t, c, env.pos.URL, "/api/v1/pos/shops", nil); res.StatusCode != http.StatusOK {
		t.Fatalf("前提のログイン: %d", res.StatusCode)
	}
	env.exec(t, `UPDATE person SET status = 'suspended' WHERE email = 'admin@example.test'`)
	if res := rawReq(t, c, env.pos.URL, "/api/v1/pos/shops", nil); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("停止した人が POS に入れた: %d", res.StatusCode)
	}
}
