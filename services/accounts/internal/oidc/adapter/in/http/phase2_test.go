package http_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/oidc/app"
	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
)

const (
	tokenURL     = issuer + "/oauth2/token"
	clientAsType = "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"
)

// thirdPartyInput は内部のアプリでない機密クライアントの登録（offline_access を許す）。
func thirdPartyInput(id string, resources ...string) app.ClientInput {
	return app.ClientInput{ID: id, Name: "外のアプリ", Kind: domain.KindConfidential, RedirectURIs: []string{rpRedirect},
		AllowedScopes: []string{"openid", "profile", "email", "offline_access"}, AccessTokenTTL: 10 * time.Minute,
		AllowedResources: resources}
}

// postForm は /oauth2/token か /oauth2/par に form を送り、状態とボディを返す（Basic は付けない）。
func (r *rig) postForm(path string, form url.Values, basicID, basicSecret string) (int, map[string]any) {
	r.t.Helper()
	req, _ := http.NewRequest("POST", r.ts.URL+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if basicSecret != "" {
		req.SetBasicAuth(basicID, basicSecret)
	}
	resp, err := r.c.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	var m map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&m)
	return resp.StatusCode, m
}

// codeFromFlow は認可の要求から、続きを通してコードを受け取る（SPA の代役）。PAR を通す機密クライアントも含む。
func (r *rig) codeFromFlow(q url.Values) string {
	r.t.Helper()
	resp := r.follow(r.authorize(q))
	code, _, _ := codeOf(r.t, resp)
	return code
}

func TestDiscoveryAdvertisesPhase2(t *testing.T) {
	r := newRig(t)
	resp, err := r.c.Get(r.ts.URL + "/.well-known/openid-configuration")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var doc map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&doc)
	if doc["pushed_authorization_request_endpoint"] != issuer+"/oauth2/par" {
		t.Fatalf("par endpoint = %v", doc["pushed_authorization_request_endpoint"])
	}
	if !contains(doc["subject_types_supported"], "pairwise") || !contains(doc["subject_types_supported"], "public") {
		t.Fatalf("subject types = %v", doc["subject_types_supported"])
	}
	if !contains(doc["token_endpoint_auth_methods_supported"], "private_key_jwt") {
		t.Fatalf("auth methods = %v", doc["token_endpoint_auth_methods_supported"])
	}
	if !contains(doc["grant_types_supported"], "refresh_token") {
		t.Fatalf("grant types = %v", doc["grant_types_supported"])
	}
	if doc["require_pushed_authorization_requests"] != false {
		t.Fatalf("require_pushed_authorization_requests = %v", doc["require_pushed_authorization_requests"])
	}
}

func contains(v any, want string) bool {
	list, _ := v.([]any)
	for _, e := range list {
		if e == want {
			return true
		}
	}
	return false
}

// PAR: 機密は認証が要る。request_uri で続きに進み、同じ request_uri は二度と使えない。PKCE の plain は PAR で拒む（06-FR-03・02）。
func TestPARFlowAndRequestURIIsOneTime(t *testing.T) {
	r := newRig(t)
	secret := registerConfidential(r, "vote-app", "openid")
	r.f.LoginAAL2(r.f.Member)
	q := authQuery("vote-app", "openid", challenge(verifier), "S256")

	if status, _ := r.postForm("/oauth2/par", q, "", ""); status != http.StatusUnauthorized {
		t.Fatalf("PAR without client auth = %d", status)
	}
	if status, body := r.postForm("/oauth2/par", authQuery("vote-app", "openid", challenge(verifier), "plain"), "vote-app", secret); status != http.StatusBadRequest || body["error"] != "invalid_request" {
		t.Fatalf("PAR with plain PKCE = %d %v", status, body)
	}
	status, body := r.postForm("/oauth2/par", q, "vote-app", secret)
	uri, _ := body["request_uri"].(string)
	if status != http.StatusCreated || !strings.HasPrefix(uri, "urn:ietf:params:oauth:request_uri:") || body["expires_in"] != float64(60) {
		t.Fatalf("PAR = %d %v", status, body)
	}

	pushed := url.Values{"client_id": {"vote-app"}, "request_uri": {uri}}
	resp := r.authorizeDirect(pushed)
	if resp.StatusCode != http.StatusFound || !strings.HasPrefix(resp.Header.Get("Location"), app.ContinuePath) {
		t.Fatalf("authorize with request_uri = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	// 二度目は使えない
	resp2 := r.authorizeDirect(pushed)
	if resp2.StatusCode != http.StatusBadRequest {
		t.Fatalf("second use of request_uri = %d", resp2.StatusCode)
	}
	// 押し付けていない要求（PAR なし）は、機密では redirect のエラーになる
	direct := r.authorizeDirect(authQuery("vote-app", "openid", challenge(verifier), "S256"))
	if loc := direct.Header.Get("Location"); !strings.Contains(loc, "error=invalid_request") {
		t.Fatalf("direct authorize of a confidential client = %q", loc)
	}
}

// private_key_jwt: PAR と トークンの両方で assertion を使える。リプレイと aud の違いは拒む（06-FR-08）。
func TestPrivateKeyJWTOverHTTP(t *testing.T) {
	r := newRig(t)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "ES256", Use: "sig"}}})
	in := thirdPartyInput("jwt-app")
	in.FirstParty = true // 同意の画面を出さない（この試験は認証の方式を見る）
	in.AuthMethod, in.JWKS = domain.AuthMethodJWT, raw
	r.f.CreateClient(in)
	r.f.LoginAAL2(r.f.Member)
	cr := func(jti, aud string) string {
		signer, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "k1"))
		tok, _ := jwt.Signed(signer).Claims(jwt.Claims{Issuer: "jwt-app", Subject: "jwt-app", Audience: jwt.Audience{aud},
			Expiry: jwt.NewNumericDate(time.Now().Add(time.Minute)), ID: jti}).Serialize()
		return tok
	}
	assertionForm := func(q url.Values, a string) url.Values {
		q = cloneValues(q)
		q.Set("client_assertion_type", clientAsType)
		q.Set("client_assertion", a)
		return q
	}
	q := authQuery("jwt-app", "openid", challenge(verifier), "S256")
	// 誤った aud は拒む
	if status, _ := r.postForm("/oauth2/par", assertionForm(q, cr("p-0", "https://evil.test")), "", ""); status != http.StatusUnauthorized {
		t.Fatalf("PAR with wrong aud = %d", status)
	}
	status, body := r.postForm("/oauth2/par", assertionForm(q, cr("p-1", issuer)), "", "")
	if status != http.StatusCreated {
		t.Fatalf("PAR with assertion = %d %v", status, body)
	}
	// 同じ jti は二度目を拒む（リプレイ）
	if status, _ := r.postForm("/oauth2/par", assertionForm(q, cr("p-1", issuer)), "", ""); status != http.StatusUnauthorized {
		t.Fatalf("replayed assertion = %d", status)
	}
	uri := body["request_uri"].(string)
	resp := r.authorizeDirect(url.Values{"client_id": {"jwt-app"}, "request_uri": {uri}})
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("authorize = %d", resp.StatusCode)
	}
	code, _, _ := codeOf(t, r.followAgreed(resp))

	// トークンの交換も assertion で（新しい jti）
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {rpRedirect},
		"code_verifier": {verifier}, "client_id": {"jwt-app"}}
	bad := assertionForm(form, cr("t-0", "https://evil.test"))
	if status, _ := r.postForm("/oauth2/token", bad, "", ""); status != http.StatusUnauthorized {
		t.Fatalf("token with wrong aud = %d", status)
	}
	good := assertionForm(form, cr("t-1", tokenURL))
	status, body = r.postForm("/oauth2/token", good, "", "")
	if status != http.StatusOK || body["id_token"] == nil {
		t.Fatalf("token with assertion = %d %v", status, body)
	}
}

// リフレッシュ: 使うたびに回り、古いものは再利用で拒む（06-FR-13）。offline_access が要る。
func TestRefreshOverHTTP(t *testing.T) {
	r := newRig(t)
	dual := r.f.CreateClient(thirdPartyInput("ext-h"))
	secret := r.takeSecret(dual)
	r.secrets["ext-h"] = secret
	r.f.LoginAAL2(r.f.Member)
	// 外のアプリは初回に同意を聞く（SPA の代役として、同意を先に答える）
	q := authQuery("ext-h", "openid offline_access", challenge(verifier), "S256")
	id := r.consentID(r.par(q, secret))
	redirect, err := r.f.Svc.FinishConsent(context.Background(), id, r.f.Session.Login, true)
	if err != nil {
		t.Fatal(err)
	}
	code := codeFromURL(t, redirect)
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {rpRedirect}, "code_verifier": {verifier}}
	status, body := r.postForm("/oauth2/token", form, "ext-h", secret)
	if status != http.StatusOK || body["refresh_token"] == nil {
		t.Fatalf("token = %d %v", status, body)
	}
	t1 := body["refresh_token"].(string)
	if _, ok := body["id_token"]; !ok {
		t.Fatal("no id token")
	}
	status, body = r.postForm("/oauth2/token", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {t1}}, "ext-h", secret)
	if status != http.StatusOK || body["refresh_token"] == nil || body["refresh_token"] == t1 || body["access_token"] == nil {
		t.Fatalf("refresh = %d %v", status, body)
	}
	t2 := body["refresh_token"].(string)
	if status, body := r.postForm("/oauth2/token", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {t1}}, "ext-h", secret); status != http.StatusBadRequest || body["error"] != "invalid_grant" {
		t.Fatalf("reused refresh token = %d %v", status, body)
	}
	if status, _ := r.postForm("/oauth2/token", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {t2}}, "ext-h", secret); status != http.StatusBadRequest {
		t.Fatalf("sibling after reuse = %d", status)
	}
}

// resource（RFC 8707）: 登録のリソースは aud になり、登録にないものは invalid_target。
func TestResourceIndicatorOverHTTP(t *testing.T) {
	r := newRig(t)
	dual := r.f.CreateClient(thirdPartyInput("ext-res", "https://api.example.test"))
	secret := r.takeSecret(dual)
	r.secrets["ext-res"] = secret
	r.f.LoginAAL2(r.f.Member)
	q := authQuery("ext-res", "openid", challenge(verifier), "S256")
	id := r.consentID(r.par(q, secret))
	redirect, err := r.f.Svc.FinishConsent(context.Background(), id, r.f.Session.Login, true)
	if err != nil {
		t.Fatal(err)
	}
	// コードは一度しか使えないので、不正な resource の試行と正しい試行で、別のコードを使う
	base := url.Values{"grant_type": {"authorization_code"}, "redirect_uri": {rpRedirect}, "code_verifier": {verifier}}
	bad := cloneValues(base)
	bad.Set("code", codeFromURL(t, redirect))
	bad.Add("resource", "https://other.example.test")
	if status, body := r.postForm("/oauth2/token", bad, "ext-res", secret); status != http.StatusBadRequest || body["error"] != "invalid_target" {
		t.Fatalf("unregistered resource = %d %v", status, body)
	}
	good := cloneValues(base)
	good.Set("code", codeFromURL(t, r.redirectOf(q)))
	good.Add("resource", "https://api.example.test")
	status, body := r.postForm("/oauth2/token", good, "ext-res", secret)
	if status != http.StatusOK {
		t.Fatalf("registered resource = %d %v", status, body)
	}
	_, claims := jwtParts(t, body["access_token"].(string))
	if claims["aud"] != "https://api.example.test" && !contains(claims["aud"], "https://api.example.test") {
		t.Fatalf("aud = %v", claims["aud"])
	}
}

// 外のアプリには仮名の sub を出す。ID トークンと UserInfo の sub は同じで、人の UUID ではない（06-FR-11）。
func TestPairwiseSubInIDTokenAndUserinfo(t *testing.T) {
	r := newRig(t)
	dual := r.f.CreateClient(thirdPartyInput("ext-p"))
	secret := r.takeSecret(dual)
	r.secrets["ext-p"] = secret
	r.f.LoginAAL2(r.f.Member)
	q := authQuery("ext-p", "openid profile", challenge(verifier), "S256")
	id := r.consentID(r.par(q, secret))
	redirect, err := r.f.Svc.FinishConsent(context.Background(), id, r.f.Session.Login, true)
	if err != nil {
		t.Fatal(err)
	}
	status, body := r.postForm("/oauth2/token", url.Values{"grant_type": {"authorization_code"}, "code": {codeFromURL(t, redirect)},
		"redirect_uri": {rpRedirect}, "code_verifier": {verifier}}, "ext-p", secret)
	if status != http.StatusOK {
		t.Fatalf("token = %d %v", status, body)
	}
	_, idClaims := jwtParts(t, body["id_token"].(string))
	sub, _ := idClaims["sub"].(string)
	if sub == "" || sub == r.f.Member.String() {
		t.Fatalf("id token sub = %q, want a pairwise value", sub)
	}
	req, _ := http.NewRequest("GET", r.ts.URL+"/oauth2/userinfo", nil)
	req.Header.Set("Authorization", "Bearer "+body["access_token"].(string))
	resp, err := r.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var ui map[string]any
	b, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(b, &ui)
	if resp.StatusCode != http.StatusOK || ui["sub"] != sub {
		t.Fatalf("userinfo = %d %v, id token sub %q", resp.StatusCode, ui, sub)
	}
}

// consentID は、外のアプリの初回の認可を続きまで進め、同意の画面の要求 id を返す（SPA の代役）。
func (r *rig) consentID(pushed url.Values) uuid.UUID {
	r.t.Helper()
	next := r.follow(r.authorizeDirect(pushed)) // 続き（ログイン済みなので同意へ）
	loc := next.Header.Get("Location")
	if !strings.HasPrefix(loc, "/consent?id=") {
		r.t.Fatalf("first use should go to consent: %q", loc)
	}
	return uuid.MustParse(strings.TrimPrefix(loc, "/consent?id="))
}

// redirectOf は、同意の済んだ認可の要求を続きまで進め、認可の結果の URL を返す。
func (r *rig) redirectOf(q url.Values) string {
	r.t.Helper()
	resp := r.follow(r.authorize(q))
	return resp.Header.Get("Location")
}

// codeFromURL は認可の結果の URL（リダイレクト）から code を読む。
func codeFromURL(t *testing.T, redirect string) string {
	t.Helper()
	u, err := url.Parse(redirect)
	if err != nil || u.Query().Get("code") == "" {
		t.Fatalf("no code in %q", redirect)
	}
	return u.Query().Get("code")
}

func cloneValues(v url.Values) url.Values {
	out := url.Values{}
	for k, vs := range v {
		out[k] = append([]string(nil), vs...)
	}
	return out
}
