package http_test

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/fumikun/hr/services/accounts/internal/oidc/app"
	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
)

const (
	userinfoHTU = issuer + "/oauth2/userinfo"
	postLogout  = "https://rp.example.test/bye"
)

// dpopProofFor は DPoP の証明を作る（htm・htu・ath を指定。jti は一意）。
func dpopProofFor(t *testing.T, key *ecdsa.PrivateKey, htm, htu, jti, ath string) string {
	t.Helper()
	jwk := jose.JSONWebKey{Key: &key.PublicKey, Algorithm: "ES256"}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: key},
		(&jose.SignerOptions{}).WithType("dpop+jwt").WithHeader("jwk", jwk.Public()))
	if err != nil {
		t.Fatal(err)
	}
	claims := map[string]any{"jti": jti, "htm": htm, "htu": htu, "iat": time.Now().Unix()}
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

func newP256(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func jktOf(t *testing.T, key *ecdsa.PrivateKey) string {
	t.Helper()
	jwk := jose.JSONWebKey{Key: &key.PublicKey}
	sum, err := jwk.Thumbprint(crypto.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(sum)
}

// do は要求を送り、状態・JSON・ヘッダを返す（form があれば form として送る）。
func (r *rig) do(method, path string, form url.Values, headers map[string]string) (int, map[string]any, http.Header) {
	r.t.Helper()
	var body *strings.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	} else {
		body = strings.NewReader("")
	}
	req, _ := http.NewRequest(method, r.ts.URL+path, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := r.c.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	var m map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&m)
	return resp.StatusCode, m, resp.Header
}

// publicDPoPClient は PKCE の公開クライアント（first_party・offline_access を許す）を作る。
func publicDPoPClient(r *rig, id string) {
	r.f.CreateClient(app.ClientInput{ID: id, Name: "SPA", Kind: domain.KindPublic, FirstParty: true, RedirectURIs: []string{rpRedirect},
		PostLogoutRedirectURIs: []string{postLogout}, AllowedScopes: []string{"openid", "offline_access"},
		AccessTokenTTL: 10 * time.Minute})
}

// exchangeWithDPoP は公開クライアントの認可コードを、DPoP の鍵で交換する。トークンの応答を返す。
func exchangeWithDPoP(r *rig, clientID string, key *ecdsa.PrivateKey, code string) (int, map[string]any) {
	r.t.Helper()
	proof := dpopProofFor(r.t, key, "POST", tokenURL, "tok-"+code[:8], "")
	status, body, _ := r.do("POST", "/oauth2/token", url.Values{"grant_type": {"authorization_code"}, "client_id": {clientID},
		"code": {code}, "redirect_uri": {rpRedirect}, "code_verifier": {verifier}}, map[string]string{"DPoP": proof})
	return status, body
}

func TestDPoPPublicClientBindsTokensAndUserinfo(t *testing.T) {
	r := newRig(t)
	publicDPoPClient(r, "spa-dpop")
	r.f.LoginAAL2(r.f.Member)
	key := newP256(t)
	code, _, _ := codeOf(t, r.followAgreed(r.authorize(authQuery("spa-dpop", "openid offline_access", challenge(verifier), "S256"))))

	// 証明がなければ、公開クライアントは拒まれる
	status, body, _ := r.do("POST", "/oauth2/token", url.Values{"grant_type": {"authorization_code"}, "client_id": {"spa-dpop"},
		"code": {code}, "redirect_uri": {rpRedirect}, "code_verifier": {verifier}}, nil)
	if status == http.StatusOK || body["error"] != "invalid_dpop_proof" {
		t.Fatalf("public without proof = %d %v", status, body)
	}
	// 証明つきで交換する（コードはまだ使えている）
	status, body = exchangeWithDPoP(r, "spa-dpop", key, code)
	if status != http.StatusOK {
		t.Fatalf("exchange = %d %v", status, body)
	}
	if body["token_type"] != "DPoP" {
		t.Fatalf("token_type = %v", body["token_type"])
	}
	access, _ := body["access_token"].(string)
	refresh, _ := body["refresh_token"].(string)
	_, claims := jwtParts(t, access)
	if _, ok := claims["cnf"]; !ok {
		t.Fatal("access token has no cnf claim")
	}
	if got := claims["cnf"].(map[string]any)["jkt"]; got != jktOf(t, key) {
		t.Fatalf("cnf.jkt = %v", got)
	}

	// UserInfo は DPoP の証明つきなら通る
	ath := base64.RawURLEncoding.EncodeToString(sha256Sum(access))
	status, body, _ = r.do("GET", "/oauth2/userinfo", nil, map[string]string{
		"Authorization": "DPoP " + access, "DPoP": dpopProofFor(t, key, "GET", userinfoHTU, "ui-1", ath)})
	if status != http.StatusOK || body["sub"] != r.f.Member.String() {
		t.Fatalf("userinfo with DPoP = %d %v", status, body)
	}
	// 同じ証明は二度使えない（jti の重複）
	replay := dpopProofFor(t, key, "GET", userinfoHTU, "ui-2", ath)
	if status, _, _ := r.do("GET", "/oauth2/userinfo", nil, map[string]string{"Authorization": "DPoP " + access, "DPoP": replay}); status != http.StatusOK {
		t.Fatalf("first use = %d", status)
	}
	if status, _, _ := r.do("GET", "/oauth2/userinfo", nil, map[string]string{"Authorization": "DPoP " + access, "DPoP": replay}); status != http.StatusUnauthorized {
		t.Fatalf("replayed proof = %d, want 401", status)
	}
	// 束縛されたトークンを Bearer で出すのは拒む
	status, _, hdr := r.do("GET", "/oauth2/userinfo", nil, map[string]string{"Authorization": "Bearer " + access})
	if status != http.StatusUnauthorized || !strings.Contains(hdr.Get("WWW-Authenticate"), "DPoP") {
		t.Fatalf("bearer use of bound token = %d %v", status, hdr.Get("WWW-Authenticate"))
	}
	// 違う鍵の証明では通らない
	other := newP256(t)
	ath2 := base64.RawURLEncoding.EncodeToString(sha256Sum(access))
	if status, _, _ := r.do("GET", "/oauth2/userinfo", nil, map[string]string{
		"Authorization": "DPoP " + access, "DPoP": dpopProofFor(t, other, "GET", userinfoHTU, "ui-3", ath2)}); status != http.StatusUnauthorized {
		t.Fatalf("other key = %d, want 401", status)
	}

	// リフレッシュトークンは同じ鍵でだけ回る（違う鍵は拒み、系列は失われない）
	refreshForm := func(proofKey *ecdsa.PrivateKey, jti string) (int, map[string]any) {
		headers := map[string]string{}
		if proofKey != nil {
			headers["DPoP"] = dpopProofFor(t, proofKey, "POST", tokenURL, jti, "")
		}
		status, body, _ := r.do("POST", "/oauth2/token", url.Values{"grant_type": {"refresh_token"}, "client_id": {"spa-dpop"},
			"refresh_token": {refresh}}, headers)
		return status, body
	}
	if status, body := refreshForm(nil, ""); status == http.StatusOK {
		t.Fatalf("refresh without proof accepted: %v", body)
	}
	if status, body := refreshForm(other, "rf-other"); status == http.StatusOK {
		t.Fatalf("refresh with another key accepted: %v", body)
	}
	status, body = refreshForm(key, "rf-same")
	if status != http.StatusOK || body["token_type"] != "DPoP" {
		t.Fatalf("refresh with the same key = %d %v", status, body)
	}
}

// 証明の型や htu が違えば、トークンの口は拒む（HTTP で）。
func TestDPoPWrongHTUAtTokenEndpointRefused(t *testing.T) {
	r := newRig(t)
	publicDPoPClient(r, "spa-htu")
	r.f.LoginAAL2(r.f.Member)
	key := newP256(t)
	code, _, _ := codeOf(t, r.followAgreed(r.authorize(authQuery("spa-htu", "openid", challenge(verifier), "S256"))))
	proof := dpopProofFor(t, key, "POST", issuer+"/oauth2/userinfo", "htu-1", "")
	status, body, _ := r.do("POST", "/oauth2/token", url.Values{"grant_type": {"authorization_code"}, "client_id": {"spa-htu"},
		"code": {code}, "redirect_uri": {rpRedirect}, "code_verifier": {verifier}}, map[string]string{"DPoP": proof})
	if status == http.StatusOK || body["error"] != "invalid_dpop_proof" {
		t.Fatalf("wrong htu = %d %v", status, body)
	}
}

// RP 起点のログアウト（06-FR-40）: 登録の戻り先へ、state を付けて送る。ログアウト済みの画面（戻り先がないとき）。
func TestEndSessionRedirectsAndEndsSession(t *testing.T) {
	r := newRig(t)
	publicDPoPClient(r, "spa-end")
	r.f.LoginAAL2(r.f.Member)
	key := newP256(t)
	code, _, _ := codeOf(t, r.followAgreed(r.authorize(authQuery("spa-end", "openid", challenge(verifier), "S256"))))
	status, body := exchangeWithDPoP(r, "spa-end", key, code)
	if status != http.StatusOK {
		t.Fatalf("exchange = %d %v", status, body)
	}
	idTok, _ := body["id_token"].(string)
	sid := r.f.Session.Login.SessionID

	// 登録にない戻り先は、戻らず 400
	q := url.Values{"id_token_hint": {idTok}, "post_logout_redirect_uri": {"https://evil.example.test/"}}
	if status, _, _ := r.do("GET", "/oauth2/end_session?"+q.Encode(), nil, nil); status != http.StatusBadRequest {
		t.Fatalf("unregistered post_logout_redirect_uri = %d, want 400", status)
	}
	// 正しい戻り先と state で、リダイレクトする。セッションを終える
	q = url.Values{"id_token_hint": {idTok}, "post_logout_redirect_uri": {postLogout}, "state": {"bye-1"}}
	resp, err := r.c.Get(r.ts.URL + "/oauth2/end_session?" + q.Encode())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != postLogout+"?state=bye-1" {
		t.Fatalf("end_session = %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	if len(r.f.Ender.Ended) != 1 || r.f.Ender.Ended[0].Session != sid {
		t.Fatalf("session not ended: %+v", r.f.Ender.Ended)
	}
	// 戻り先がなければ、ログアウト済みの画面へ（POST でも受ける）
	status, _, hdr := r.do("POST", "/oauth2/end_session", url.Values{"id_token_hint": {idTok}}, nil)
	if status != http.StatusFound || hdr.Get("Location") != "/logged-out" {
		t.Fatalf("post without redirect = %d %s", status, hdr.Get("Location"))
	}
	// ヒントの署名が違えば 400
	if status, _, _ := r.do("GET", "/oauth2/end_session?id_token_hint="+url.QueryEscape(idTok+"x"), nil, nil); status != http.StatusBadRequest {
		t.Fatalf("broken hint = %d", status)
	}
}

func TestDiscoveryAdvertisesPhase3(t *testing.T) {
	r := newRig(t)
	status, doc, _ := r.do("GET", "/.well-known/openid-configuration", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("discovery = %d", status)
	}
	if doc["end_session_endpoint"] != issuer+"/oauth2/end_session" {
		t.Fatalf("end_session_endpoint = %v", doc["end_session_endpoint"])
	}
	if doc["backchannel_logout_supported"] != true || doc["backchannel_logout_session_supported"] != true {
		t.Fatalf("backchannel = %v / %v", doc["backchannel_logout_supported"], doc["backchannel_logout_session_supported"])
	}
	if !contains(doc["dpop_signing_alg_values_supported"], "ES256") || !contains(doc["dpop_signing_alg_values_supported"], "PS256") {
		t.Fatalf("dpop algs = %v", doc["dpop_signing_alg_values_supported"])
	}
}

func sha256Sum(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}
