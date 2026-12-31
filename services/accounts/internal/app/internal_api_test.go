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

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/services/accounts/db/migrations"
	"github.com/fumikun/hr/services/accounts/internal/config"
)

// TestInternalAPIAuthAndSync は、KOS のサービスの呼び出しを端から端まで確かめる（client_credentials → /api/v1/internal/*）。
// 確かめること: token がない 401・権限（スコープ）がない 403・許可の同期（PUT の全体の置き換え）・取り消しのあと一覧から消えること。
func TestInternalAPIAuthAndSync(t *testing.T) {
	pool := testdb.NewWith(t, migrations.FS)
	const origin = "http://accounts.example.test"
	env := map[string]string{
		"ACCOUNTS_DATABASE_URL": pool.Config().ConnString(),
		"ID_PUBLIC_ORIGIN":      origin,
		"APP_ENV":               "development",
		"ENC_KEYS_OIDC":         "k1:" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x44}, 32)),
	}
	cfg, err := config.Load(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	srv, cleanup, err := Build(context.Background(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	ts := httptest.NewServer(srv.Handler)
	defer ts.Close()

	// KOS のサービスの登録（private_key_jwt・service・2つのスコープ）。秘密鍵はテストだけが持つ
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	jwks, _ := json.Marshal(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "ES256", Use: "sig"}}})
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO oidc_client (id, name, kind, first_party, redirect_uris, allowed_scopes, subject_type, sector_id,
		auth_method, jwks, service) VALUES ('hr-svc', 'KOS（試験）', 'confidential', false, ARRAY['https://system.example.test/cb'],
		ARRAY['accounts:buddycom.sync', 'accounts:buddycom.read'], 'pairwise', 'system.example.test', 'private_key_jwt', $1::jsonb, true)`, jwks); err != nil {
		t.Fatal(err)
	}
	person := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO account (id, email, display_name, status) VALUES ($1, 'student@example.test', '山田 太郎', 'active')`, person); err != nil {
		t.Fatal(err)
	}

	token := func(scope string) string {
		t.Helper()
		signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "k1"))
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		as, err := jwt.Signed(signer).Claims(jwt.Claims{Issuer: "hr-svc", Subject: "hr-svc", Audience: jwt.Audience{origin},
			Expiry: jwt.NewNumericDate(now.Add(4 * time.Minute)), IssuedAt: jwt.NewNumericDate(now), ID: uuid.NewString()}).Serialize()
		if err != nil {
			t.Fatal(err)
		}
		form := url.Values{"grant_type": {"client_credentials"}, "scope": {scope},
			"client_assertion_type": {"urn:ietf:params:oauth:client-assertion-type:jwt-bearer"}, "client_assertion": {as}}
		res, err := http.PostForm(ts.URL+"/oauth2/token", form)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var body struct {
			AccessToken string `json:"access_token"`
		}
		if res.StatusCode != http.StatusOK {
			b, _ := io.ReadAll(res.Body)
			t.Fatalf("token %q: %d %s", scope, res.StatusCode, b)
		}
		if err := json.NewDecoder(res.Body).Decode(&body); err != nil || body.AccessToken == "" {
			t.Fatalf("token body: %v", err)
		}
		return body.AccessToken
	}

	do := func(method, path, bearer, body string) int {
		t.Helper()
		req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}

	entPath := "/api/v1/internal/buddycom/entitlements/" + person.String()
	entBody := `{"entitlements":[{"id":"` + uuid.NewString() + `","loginId":"11401","kind":"personal","displayName":"山田 太郎",` +
		`"validFrom":"2026-01-01T00:00:00Z","approved":true,"revoked":false}]}`

	// token がない・壊れている → 401
	if got := do(http.MethodPut, entPath, "", entBody); got != http.StatusUnauthorized {
		t.Fatalf("no token: %d", got)
	}
	if got := do(http.MethodPut, entPath, "not-a-token", entBody); got != http.StatusUnauthorized {
		t.Fatalf("bad token: %d", got)
	}
	// 人の Cookie なしで、ほかの aud を名乗る token も使えない（ここでは署名の別の鍵で作ったものを送る）
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	os, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: other}, (&jose.SignerOptions{}).WithHeader("kid", "k1"))
	forged, _ := jwt.Signed(os).Claims(jwt.Claims{Issuer: origin, Subject: "hr-svc", Audience: jwt.Audience{"accounts-internal"},
		Expiry: jwt.NewNumericDate(time.Now().Add(time.Minute))}).Serialize()
	if got := do(http.MethodPut, entPath, forged, entBody); got != http.StatusUnauthorized {
		t.Fatalf("forged token: %d", got)
	}

	// 同期の権限（sync）の token で置き換えられる。読みの権限（read）が要る一覧は 403
	sync := token("accounts:buddycom.sync")
	if got := do(http.MethodPut, entPath, sync, entBody); got != http.StatusNoContent {
		t.Fatalf("sync replace: %d", got)
	}
	logins := "/api/v1/internal/buddycom/logins?personId=" + person.String()
	if got := do(http.MethodGet, logins, sync, ""); got != http.StatusForbidden {
		t.Fatalf("sync token on read: %d (want 403)", got)
	}
	read := token("accounts:buddycom.read")
	if got := do(http.MethodGet, logins, read, ""); got != http.StatusOK {
		t.Fatalf("read logins: %d", got)
	}
	if got := do(http.MethodPut, entPath, read, entBody); got != http.StatusForbidden {
		t.Fatalf("read token on sync: %d (want 403)", got)
	}

	// 未登録の人は 404。テナントは設定してから SAML で使う
	if got := do(http.MethodPut, "/api/v1/internal/buddycom/entitlements/"+uuid.NewString(), sync, entBody); got != http.StatusNotFound {
		t.Fatalf("unknown person: %d", got)
	}
	if got := do(http.MethodPut, "/api/v1/internal/buddycom/tenant", sync, `{"domain":"buddycom.example.test"}`); got != http.StatusNoContent {
		t.Fatalf("tenant: %d", got)
	}

	// 取り消し（DELETE）のあと、写しは空になる
	if got := do(http.MethodDelete, entPath, sync, ""); got != http.StatusNoContent {
		t.Fatalf("delete: %d", got)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM buddycom_entitlement WHERE person_id = $1`, person).Scan(&n); err != nil || n != 0 {
		t.Fatalf("after delete: %d %v", n, err)
	}
}
