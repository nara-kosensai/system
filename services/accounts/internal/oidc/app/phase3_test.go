package app_test

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/fumikun/hr/services/accounts/internal/oidc/app"
	"github.com/fumikun/hr/services/accounts/internal/oidc/oidctest"
)

// dpopProof は DPoP の証明を作る（試験用。typ・htm・htu・iat・jti・ath を指定する）。
func dpopProof(t *testing.T, key *ecdsa.PrivateKey, typ, htm, htu, jti string, iat time.Time, ath string) string {
	t.Helper()
	jwk := jose.JSONWebKey{Key: &key.PublicKey, Algorithm: "ES256"}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: key},
		(&jose.SignerOptions{}).WithType(jose.ContentType(typ)).WithHeader("jwk", jwk.Public()))
	if err != nil {
		t.Fatal(err)
	}
	claims := map[string]any{"jti": jti, "htm": htm, "htu": htu, "iat": iat.Unix()}
	if ath != "" {
		claims["ath"] = ath
	}
	b, _ := json.Marshal(claims)
	obj, err := signer.Sign(b)
	if err != nil {
		t.Fatal(err)
	}
	s, err := obj.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// thumb は鍵の thumbprint（jkt）。
func thumb(t *testing.T, key *ecdsa.PrivateKey) string {
	t.Helper()
	jwk := jose.JSONWebKey{Key: &key.PublicKey}
	sum, err := jwk.Thumbprint(crypto.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(sum)
}

func newKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

const tokenHTU = issuerURL + "/oauth2/token"

func wantDPoPError(t *testing.T, err error, what string) {
	t.Helper()
	var oe *oidc.Error
	if err == nil || !errors.As(err, &oe) || string(oe.ErrorType) != "invalid_dpop_proof" {
		t.Fatalf("%s: err = %v, want invalid_dpop_proof", what, err)
	}
}

// ---- DPoP（06-FR-14）----

func TestDPoPProofChecks(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	key := newKey(t)
	now := f.Clock.Now()

	// 正しい証明は鍵の thumbprint を返す
	jkt, err := f.Svc.VerifyDPoP(ctx, dpopProof(t, key, "dpop+jwt", "POST", tokenHTU, "j-ok", now, ""), "POST", tokenHTU, "")
	if err != nil || jkt != thumb(t, key) {
		t.Fatalf("happy path: jkt=%q err=%v", jkt, err)
	}
	// 同じ証明の再使用は拒む（jti の重複）
	_, err = f.Svc.VerifyDPoP(ctx, dpopProof(t, key, "dpop+jwt", "POST", tokenHTU, "j-ok", now, ""), "POST", tokenHTU, "")
	wantDPoPError(t, err, "replayed jti")

	cases := map[string]string{
		"wrong htm":         dpopProof(t, key, "dpop+jwt", "GET", tokenHTU, "j-htm", now, ""),
		"wrong htu":         dpopProof(t, key, "dpop+jwt", "POST", issuerURL+"/oauth2/userinfo", "j-htu", now, ""),
		"stale iat":         dpopProof(t, key, "dpop+jwt", "POST", tokenHTU, "j-stale", now.Add(-61*time.Second), ""),
		"iat in the future": dpopProof(t, key, "dpop+jwt", "POST", tokenHTU, "j-future", now.Add(time.Minute), ""),
		"wrong typ":         dpopProof(t, key, "jwt", "POST", tokenHTU, "j-typ", now, ""),
	}
	for what, proof := range cases {
		_, err := f.Svc.VerifyDPoP(ctx, proof, "POST", tokenHTU, "")
		wantDPoPError(t, err, what)
	}
	// 証明がない
	_, err = f.Svc.VerifyDPoP(ctx, "", "POST", tokenHTU, "")
	wantDPoPError(t, err, "missing proof")

	// ath: 資源の口では、アクセストークンの SHA-256 と一致しなければ拒む
	const at = "access-token-value"
	sum := sha256.Sum256([]byte(at))
	ath := base64.RawURLEncoding.EncodeToString(sum[:])
	if _, err := f.Svc.VerifyDPoP(ctx, dpopProof(t, key, "dpop+jwt", "GET", issuerURL+"/oauth2/userinfo", "j-ath-bad", now, "wrong"),
		"GET", issuerURL+"/oauth2/userinfo", at); err == nil {
		t.Fatal("ath mismatch accepted")
	}
	if _, err := f.Svc.VerifyDPoP(ctx, dpopProof(t, key, "dpop+jwt", "GET", issuerURL+"/oauth2/userinfo", "j-ath-ok", now, ath),
		"GET", issuerURL+"/oauth2/userinfo", at); err != nil {
		t.Fatalf("ath ok: %v", err)
	}
	// 公開鍵のない（jwk がない）証明は拒む
	noKey := jwtWithoutJWK(t, key)
	_, err = f.Svc.VerifyDPoP(ctx, noKey, "POST", tokenHTU, "")
	wantDPoPError(t, err, "no jwk")
}

// jwtWithoutJWK は jwk のヘッダのない証明（署名は鍵で作るが、公開鍵は載せない）。
func jwtWithoutJWK(t *testing.T, key *ecdsa.PrivateKey) string {
	t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: key},
		(&jose.SignerOptions{}).WithType("dpop+jwt"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"jti": "j-nojwk", "htm": "POST", "htu": tokenHTU, "iat": time.Now().Unix()})
	obj, err := signer.Sign(b)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := obj.CompactSerialize()
	return s
}

// bindRefresh は、束縛した鍵で認可コードを交換し、リフレッシュトークンとアクセストークンを作る。
func bindRefresh(t *testing.T, f *oidctest.Fixture, client, jkt string) (refresh, access string) {
	t.Helper()
	ctx := context.Background()
	f.LoginAAL2(f.Member)
	row := authRequest(t, f.Svc, client, []string{"openid", "offline_access"})
	if _, _, err := f.Svc.IssueCode(ctx, row.ID, *f.Session.Login); err != nil {
		t.Fatal(err)
	}
	a, _, r, err := f.Svc.IssueCodeTokens(ctx, row.ID, nil, jkt)
	if err != nil {
		t.Fatal(err)
	}
	return r, a
}

func TestBoundRefreshNeedsSameKey(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	cl := refreshClient(t, f, "ext-dpop")
	k1, k2 := newKey(t), newKey(t)
	refresh, access := bindRefresh(t, f, "ext-dpop", thumb(t, k1))

	// アクセストークンは鍵に束縛される（cnf.jkt の記録）
	if jkt, found, err := f.Svc.BoundJKT(ctx, access); err != nil || !found || jkt != thumb(t, k1) {
		t.Fatalf("access binding: jkt=%q found=%v err=%v", jkt, found, err)
	}
	// 証明がなければ拒む
	if _, _, _, _, err := f.Svc.RotateRefresh(ctx, cl, refresh, nil, nil, ""); err == nil {
		t.Fatal("refresh without proof accepted")
	}
	// 違う鍵では拒む（そして、系列は失効させない）
	if _, _, _, _, err := f.Svc.RotateRefresh(ctx, cl, refresh, nil, nil, thumb(t, k2)); err == nil {
		t.Fatal("refresh with another key accepted")
	}
	// 同じ鍵なら回転できる
	next, _, _, _, err := f.Svc.RotateRefresh(ctx, cl, refresh, nil, nil, thumb(t, k1))
	if err != nil || next == "" {
		t.Fatalf("refresh with the same key: %v", err)
	}
}

// ---- Back-Channel Logout（06-FR-41）と、人の停止（06-FR-15）----

// logoutRecorder は logout_token を受けるモックの RP。fail の間は 500 を返す。
type logoutRecorder struct {
	mu     sync.Mutex
	tokens []string
	fail   bool
}

func (l *logoutRecorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fail {
		http.Error(w, "down", http.StatusInternalServerError)
		return
	}
	_ = r.ParseForm()
	l.tokens = append(l.tokens, r.PostForm.Get("logout_token"))
	w.WriteHeader(http.StatusOK)
}

func (l *logoutRecorder) take() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := l.tokens
	l.tokens = nil
	return out
}

// verifyLogoutToken は logout_token の署名（公開鍵）と中身を確かめる（仕様の形）。
func verifyLogoutToken(t *testing.T, f *oidctest.Fixture, tok string) map[string]any {
	t.Helper()
	ctx := context.Background()
	obj, err := jose.ParseSigned(tok, []jose.SignatureAlgorithm{jose.ES256})
	if err != nil {
		t.Fatalf("parse logout token: %v", err)
	}
	if typ, _ := obj.Signatures[0].Header.ExtraHeaders[jose.HeaderKey("typ")].(string); typ != "logout+jwt" {
		t.Fatalf("typ = %q", typ)
	}
	keys, err := (&app.Storage{S: f.Svc}).KeySet(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var payload []byte
	for _, k := range keys {
		if k.ID() == obj.Signatures[0].Header.KeyID {
			if payload, err = obj.Verify(k.Key()); err != nil {
				t.Fatalf("logout token signature: %v", err)
			}
		}
	}
	if payload == nil {
		t.Fatal("signing key not in JWKS")
	}
	var c map[string]any
	if err := json.Unmarshal(payload, &c); err != nil {
		t.Fatal(err)
	}
	if _, has := c["nonce"]; has {
		t.Fatal("logout token has a nonce")
	}
	if ev, _ := c["events"].(map[string]any); ev["http://schemas.openid.net/event/backchannel-logout"] == nil {
		t.Fatalf("events = %v", c["events"])
	}
	if c["jti"] == nil || c["iat"] == nil {
		t.Fatalf("claims = %v", c)
	}
	return c
}

func TestBackChannelLogoutDeliveredAndRetried(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	rec := &logoutRecorder{fail: true}
	srv := httptest.NewServer(rec)
	t.Cleanup(srv.Close)

	in := thirdParty("ext-bc", rpRedirect)
	in.BackchannelLogoutURI = srv.URL + "/logout"
	f.CreateClient(in)
	cl, err := f.Svc.GetClient(ctx, "ext-bc")
	if err != nil {
		t.Fatal(err)
	}
	_, _, _ = issueWithScopes(t, f, "ext-bc", "openid offline_access")
	sid := f.Session.Login.SessionID

	end := app.SessionsEnded{PersonID: f.Member, SessionID: &sid, Reason: "logout"}
	// 最初の送信は失敗する。outbox と同じく、エラーを返して、あとでやり直す
	if err := f.Svc.HandleSessionsEnded(ctx, end); err == nil {
		t.Fatal("failed delivery reported as success")
	}
	rec.mu.Lock()
	rec.fail = false
	rec.mu.Unlock()
	if err := f.Svc.HandleSessionsEnded(ctx, end); err != nil {
		t.Fatalf("retry: %v", err)
	}
	toks := rec.take()
	if len(toks) == 0 {
		t.Fatal("no logout token delivered")
	}
	c := verifyLogoutToken(t, f, toks[len(toks)-1])
	wantSub, err := f.Svc.Subject(ctx, cl, f.Member)
	if err != nil {
		t.Fatal(err)
	}
	if c["iss"] != issuerURL || c["aud"] != "ext-bc" || c["sub"] != wantSub {
		t.Fatalf("iss/aud/sub = %v / %v / %v", c["iss"], c["aud"], c["sub"])
	}
	if c["sid"] != app.SessionSID(sid, "ext-bc") {
		t.Fatalf("sid = %v", c["sid"])
	}
	// 送り終えたものは、もう送らない（同じセッションの二度目の終了で）
	if err := f.Svc.HandleSessionsEnded(ctx, end); err != nil {
		t.Fatal(err)
	}
	if n := len(rec.take()); n != 0 {
		t.Fatalf("logout sent again: %d", n)
	}
}

func TestSuspensionRevokesRefreshAndSendsLogout(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	rec := &logoutRecorder{}
	srv := httptest.NewServer(rec)
	t.Cleanup(srv.Close)
	in := thirdParty("ext-susp", rpRedirect)
	in.BackchannelLogoutURI = srv.URL + "/logout"
	f.CreateClient(in)
	cl, err := f.Svc.GetClient(ctx, "ext-susp")
	if err != nil {
		t.Fatal(err)
	}
	refresh, _, _ := issueWithScopes(t, f, "ext-susp", "openid offline_access")
	if _, _, _, _, err := f.Svc.RotateRefresh(ctx, cl, refresh, nil, nil, ""); err != nil {
		t.Fatalf("before suspension: %v", err)
	}
	// 停止（セッションは全部。sessionId は null）
	refresh2, _, _ := issueWithScopes(t, f, "ext-susp", "openid offline_access")
	if err := f.Svc.HandleSessionsEnded(ctx, app.SessionsEnded{PersonID: f.Member, Reason: "suspended"}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err := f.Svc.RotateRefresh(ctx, cl, refresh2, nil, nil, ""); err == nil {
		t.Fatal("refresh token survived suspension")
	}
	// 人の全部のセッション（二つ）について、そのクライアントへ一つずつ送る
	if n := len(rec.take()); n != 2 {
		t.Fatalf("logout tokens after suspension = %d, want 2", n)
	}
}

// ---- RP 起点のログアウト（06-FR-40）----

func TestEndSessionByHint(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	in := thirdParty("ext-end", rpRedirect)
	in.PostLogoutRedirectURIs = []string{"https://rp.example.test/bye"}
	f.CreateClient(in)
	_, _, _ = issueWithScopes(t, f, "ext-end", "openid")
	sid := f.Session.Login.SessionID
	cl, err := f.Svc.GetClient(ctx, "ext-end")
	if err != nil {
		t.Fatal(err)
	}
	sub, _ := f.Svc.Subject(ctx, cl, f.Member)
	hint := func(exp time.Time, sidValue, subject string) string {
		s, err := f.Svc.SignForTest(ctx, map[string]any{"iss": issuerURL, "aud": "ext-end", "sub": subject,
			"sid": sidValue, "iat": f.Clock.Now().Unix(), "exp": exp.Unix()})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	good := hint(f.Clock.Now().Add(-time.Hour), app.SessionSID(sid, "ext-end"), sub) // 期限切れでも使える
	redirect := "https://rp.example.test/bye"

	got, err := f.Svc.EndSession(ctx, app.EndSessionRequest{IDTokenHint: good, PostLogoutRedirectURI: redirect})
	if err != nil || got != redirect {
		t.Fatalf("expired hint: got %q err %v", got, err)
	}
	if len(f.Ender.Ended) != 1 || f.Ender.Ended[0].Session != sid || f.Ender.Ended[0].Person != f.Member {
		t.Fatalf("ended = %+v", f.Ender.Ended)
	}
	// 登録にない戻り先は拒む（完全一致）
	if _, err := f.Svc.EndSession(ctx, app.EndSessionRequest{IDTokenHint: good, PostLogoutRedirectURI: "https://rp.example.test/bye/x"}); err == nil {
		t.Fatal("unregistered post_logout_redirect_uri accepted")
	}
	// 署名が違う（中身を変えた）ヒントは拒む
	parts := strings.Split(good, ".")
	payload, _ := base64.RawURLEncoding.DecodeString(parts[1])
	forged := strings.Replace(string(payload), app.SessionSID(sid, "ext-end"), "forged", 1)
	bad := parts[0] + "." + base64.RawURLEncoding.EncodeToString([]byte(forged)) + "." + parts[2]
	if _, err := f.Svc.EndSession(ctx, app.EndSessionRequest{IDTokenHint: bad}); err == nil {
		t.Fatal("forged id_token_hint accepted")
	}
	// sub が合わないヒントは拒む（別の人のセッションを終えない）
	if _, err := f.Svc.EndSession(ctx, app.EndSessionRequest{IDTokenHint: hint(f.Clock.Now().Add(time.Minute), app.SessionSID(sid, "ext-end"), "someone-else")}); err == nil {
		t.Fatal("mismatched sub accepted")
	}
	// ヒントがなければ拒む
	if _, err := f.Svc.EndSession(ctx, app.EndSessionRequest{}); err == nil {
		t.Fatal("request without id_token_hint accepted")
	}
}
