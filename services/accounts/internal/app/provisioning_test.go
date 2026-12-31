package app

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/services/accounts/db/migrations"
	"github.com/fumikun/hr/services/accounts/internal/config"
)

// provRig は KOS（サービス）の口を、本物の Build で立てた試験の環境。サービスの登録は scopes のスコープを持つ。
type provRig struct {
	t    *testing.T
	pool *pgxpool.Pool
	ts   *httptest.Server
	key  *ecdsa.PrivateKey
}

const provOrigin = "http://accounts.example.test"

func newProvRig(t *testing.T) *provRig {
	t.Helper()
	pool := testdb.NewWith(t, migrations.FS)
	env := map[string]string{
		"ACCOUNTS_DATABASE_URL":   pool.Config().ConnString(),
		"ID_PUBLIC_ORIGIN":        provOrigin,
		"APP_ENV":                 "development",
		"ENC_KEYS_OIDC":           "k1:" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x44}, 32)),
		"ACCOUNTS_RETURN_ORIGINS": "https://system.example.test",
	}
	cfg, err := config.Load(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	srv, cleanup, err := Build(context.Background(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	jwks, _ := json.Marshal(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "ES256", Use: "sig"}}})
	if _, err := pool.Exec(context.Background(), `INSERT INTO oidc_client (id, name, kind, first_party, redirect_uris, allowed_scopes, subject_type, sector_id,
		auth_method, jwks, service) VALUES ('hr-prov', 'KOS（試験）', 'confidential', false, ARRAY['https://system.example.test/cb'],
		ARRAY['accounts:account.provision', 'accounts:buddycom.read'], 'pairwise', 'system.example.test', 'private_key_jwt', $1::jsonb, true)`, jwks); err != nil {
		t.Fatal(err)
	}
	return &provRig{t: t, pool: pool, ts: ts, key: key}
}

// token は KOS のサービスの token を取る（scope のスコープ）。
func (r *provRig) token(scope string) string {
	r.t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: r.key}, (&jose.SignerOptions{}).WithHeader("kid", "k1"))
	if err != nil {
		r.t.Fatal(err)
	}
	now := time.Now()
	as, err := jwt.Signed(signer).Claims(jwt.Claims{Issuer: "hr-prov", Subject: "hr-prov", Audience: jwt.Audience{provOrigin},
		Expiry: jwt.NewNumericDate(now.Add(4 * time.Minute)), IssuedAt: jwt.NewNumericDate(now), ID: uuid.NewString()}).Serialize()
	if err != nil {
		r.t.Fatal(err)
	}
	form := url.Values{"grant_type": {"client_credentials"}, "scope": {scope},
		"client_assertion_type": {"urn:ietf:params:oauth:client-assertion-type:jwt-bearer"}, "client_assertion": {as}}
	res, err := http.PostForm(r.ts.URL+"/oauth2/token", form)
	if err != nil {
		r.t.Fatal(err)
	}
	defer res.Body.Close()
	var body struct {
		AccessToken string `json:"access_token"`
	}
	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(res.Body)
		r.t.Fatalf("token %q: %d %s", scope, res.StatusCode, b)
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil || body.AccessToken == "" {
		r.t.Fatalf("token body: %v", err)
	}
	return body.AccessToken
}

// do は内部 API を呼び、状態と本文を返す。
func (r *provRig) do(method, path, bearer, body string) (int, []byte) {
	r.t.Helper()
	req, _ := http.NewRequest(method, r.ts.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b
}

// TestProvisionScopesAndIdempotency は、人の作成・更新の口の権限（スコープ）と冪等性を確かめる。
func TestProvisionScopesAndIdempotency(t *testing.T) {
	r := newProvRig(t)
	person := uuid.New()
	path := "/api/v1/internal/accounts/" + person.String()
	body := `{"email":"Student@Example.test","displayName":"山田 太郎"}`
	prov := r.token("accounts:account.provision")

	if got, _ := r.do(http.MethodPut, path, "", body); got != http.StatusUnauthorized {
		t.Fatalf("no token: %d (want 401)", got)
	}
	if got, _ := r.do(http.MethodPut, path, r.token("accounts:buddycom.read"), body); got != http.StatusForbidden {
		t.Fatalf("wrong scope: %d (want 403)", got)
	}
	got, b := r.do(http.MethodPut, path, prov, body)
	if got != http.StatusOK || !strings.Contains(string(b), `"created":true`) {
		t.Fatalf("create: %d %s", got, b)
	}
	// 同じ内容をもう一度送っても、作り直さない（created は偽）
	if got, b := r.do(http.MethodPut, path, prov, body); got != http.StatusOK || !strings.Contains(string(b), `"created":false`) {
		t.Fatalf("repeat: %d %s", got, b)
	}
	// 名前を変える（メールは小文字で保存する）
	if got, _ := r.do(http.MethodPut, path, prov, `{"email":"new@example.test","displayName":"山田 次郎"}`); got != http.StatusOK {
		t.Fatalf("update: %d", got)
	}
	var email, name string
	if err := r.pool.QueryRow(context.Background(), `SELECT email, display_name FROM account WHERE id = $1`, person).Scan(&email, &name); err != nil {
		t.Fatal(err)
	}
	if email != "new@example.test" || name != "山田 次郎" {
		t.Fatalf("after update: %q %q", email, name)
	}
}

func TestWithdrawAccountEndToEnd(t *testing.T) {
	r := newProvRig(t)
	ctx := context.Background()
	person := uuid.New()
	path := "/api/v1/internal/accounts/" + person.String()
	prov := r.token("accounts:account.provision")
	if got, _ := r.do(http.MethodPut, path, prov, `{"email":"leaver@example.test","displayName":"退会する人"}`); got != http.StatusOK {
		t.Fatalf("provision: %d", got)
	}
	// 資格情報・連携・割り当て・セッション
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := r.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO passkey (id, person_id, credential_id, public_key, sign_count, backup_eligible, backup_state) VALUES ($1, $2, $3, $4, 0, false, false)`,
		uuid.New(), person, []byte("cred-1"), []byte("pk-1"))
	exec(`INSERT INTO totp_factor (person_id, secret_enc, confirmed_at) VALUES ($1, $2, now())`, person, []byte("secret"))
	exec(`INSERT INTO recovery_code (id, person_id, code_hash, generation) VALUES ($1, $2, $3, 1)`, uuid.New(), person, []byte("h"))
	exec(`INSERT INTO federated_identity (id, person_id, provider, tenant, subject) VALUES ($1, $2, 'microsoft', 'tid-1', 'oid-1')`, uuid.New(), person)
	exec(`INSERT INTO buddycom_entitlement (id, person_id, login_id, kind, valid_from, approved, revoked, synced_at) VALUES ($1, $2, '11401', 'personal', now(), true, false, now())`,
		uuid.New(), person)
	exec(`INSERT INTO session (id, token_hash, person_id, amr, aal, auth_time, factor_times, created_at, last_seen_at, expires_at)
		VALUES ($1, $2, $3, '{pwd}', 'aal1', now(), '{}', now(), now(), now() + interval '1 day')`, uuid.New(), []byte("tok-1"), person)

	withdraw := path + "/withdraw"
	if got, _ := r.do(http.MethodPost, withdraw, "", ""); got != http.StatusUnauthorized {
		t.Fatalf("no token: %d (want 401)", got)
	}
	if got, _ := r.do(http.MethodPost, withdraw, r.token("accounts:buddycom.read"), ""); got != http.StatusForbidden {
		t.Fatalf("wrong scope: %d (want 403)", got)
	}
	if got, _ := r.do(http.MethodPost, "/api/v1/internal/accounts/"+uuid.NewString()+"/withdraw", prov, ""); got != http.StatusNotFound {
		t.Fatalf("unknown person: %d (want 404)", got)
	}
	if got, b := r.do(http.MethodPost, withdraw, prov, ""); got != http.StatusNoContent {
		t.Fatalf("withdraw: %d %s", got, b)
	}

	count := func(sql string, args ...any) int {
		t.Helper()
		var n int
		if err := r.pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, tbl := range []string{"passkey", "totp_factor", "recovery_code", "federated_identity", "buddycom_entitlement"} {
		if n := count("SELECT count(*) FROM "+tbl+" WHERE person_id = $1", person); n != 0 {
			t.Fatalf("%s still has %d rows after withdrawal", tbl, n)
		}
	}
	if n := count(`SELECT count(*) FROM session WHERE person_id = $1 AND revoked_at IS NULL`, person); n != 0 {
		t.Fatalf("%d sessions still alive", n)
	}
	var email, name, status string
	if err := r.pool.QueryRow(ctx, `SELECT email, display_name, status FROM account WHERE id = $1`, person).Scan(&email, &name, &status); err != nil {
		t.Fatal(err)
	}
	if email != "withdrawn-"+person.String()+"@invalid" || name != "退会したユーザー" || status != "withdrawn" {
		t.Fatalf("anonymised = %q %q %q", email, name, status)
	}
	// イベント（RP のログアウトと、KOS への退会）は一度だけ出ている
	events := count(`SELECT count(*) FROM outbox_events WHERE aggregate_id = $1 AND payload->>'event' = 'withdrawn'`, person)
	if events != 1 {
		t.Fatalf("withdrawn lifecycle events = %d, want 1", events)
	}
	all := count(`SELECT count(*) FROM outbox_events WHERE aggregate_id = $1`, person)

	// もう一度: 同じ結果で、イベントは増えない（冪等）
	if got, b := r.do(http.MethodPost, withdraw, prov, ""); got != http.StatusNoContent {
		t.Fatalf("repeat withdraw: %d %s", got, b)
	}
	if n := count(`SELECT count(*) FROM outbox_events WHERE aggregate_id = $1`, person); n != all {
		t.Fatalf("repeat withdraw emitted events: %d -> %d", all, n)
	}
	if err := r.pool.QueryRow(ctx, `SELECT status FROM account WHERE id = $1`, person).Scan(&status); err != nil || status != "withdrawn" {
		t.Fatalf("status after repeat = %q %v", status, err)
	}
}
