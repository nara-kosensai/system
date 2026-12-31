package http_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/google/uuid"

	oidchttp "github.com/fumikun/hr/services/accounts/internal/oidc/adapter/in/http"
	"github.com/fumikun/hr/services/accounts/internal/oidc/app"
	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
	"github.com/fumikun/hr/services/accounts/internal/oidc/oidctest"
	"github.com/fumikun/hr/services/accounts/internal/oidc/port"
)

const (
	issuer     = "https://hr.example.test"
	rpRedirect = "https://rp.example.test/cb"
	// 分けたときの値（IdP の公開の origin と、SPA の origin）
	splitIssuer = "https://accounts.example.test"
	splitSPA    = "https://hr.example.test"
	verifier    = "test-verifier-0123456789-abcdefghijklmnopqrstuvwxyz"
)

// rig は HTTP の入口と、RP の代役（リダイレクトを追わない HTTP クライアント）。
// secrets は機密クライアントの秘密（認可は PAR を通す。06-FR-03）。
type rig struct {
	t       *testing.T
	f       *oidctest.Fixture
	ts      *httptest.Server
	c       *http.Client
	secrets map[string]string
	issuer  string // IdP の公開の origin（発行者）
	spa     string // SPA の origin（ログインなどの画面）
}

// newRig は発行者だけの既定の組み（SPA の origin は空。画面への送り先は相対のまま）。
func newRig(t *testing.T) *rig { return newRigWith(t, issuer, "") }

// newRigWith は発行者と SPA の origin を分けて組む（ID_PUBLIC_ORIGIN と AUTH_URL の違いを再現する）。
func newRigWith(t *testing.T, iss, spa string) *rig {
	t.Helper()
	f := oidctest.New(t, true)
	f.Svc.Origin = iss
	h, err := oidchttp.New(f.Svc, iss, spa, nil)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	h.Register(mux)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &rig{t: t, f: f, ts: ts, c: c, secrets: map[string]string{}, issuer: iss, spa: spa}
}

func challenge(v string) string {
	h := sha256.Sum256([]byte(v))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

// authorize は認可の要求を送る。機密クライアントは PAR を通してから（request_uri で）送る。応答（リダイレクト先）を返す。
func (r *rig) authorize(q url.Values) *http.Response {
	r.t.Helper()
	if secret, ok := r.secrets[q.Get("client_id")]; ok {
		q = r.par(q, secret)
	}
	return r.authorizeDirect(q)
}

// par は PAR（/oauth2/par）に要求を押し付け、request_uri だけの認可の要求を返す。
func (r *rig) par(q url.Values, secret string) url.Values {
	r.t.Helper()
	status, body := r.pushRaw(q, q.Get("client_id"), secret)
	if status != http.StatusCreated {
		r.t.Fatalf("par = %d %v", status, body)
	}
	uri, _ := body["request_uri"].(string)
	return url.Values{"client_id": {q.Get("client_id")}, "request_uri": {uri}}
}

// pushRaw は /oauth2/par に form を送る。secret が空なら認証なし。
func (r *rig) pushRaw(form url.Values, clientID, secret string) (int, map[string]any) {
	r.t.Helper()
	req, _ := http.NewRequest("POST", r.ts.URL+"/oauth2/par", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if secret != "" {
		req.SetBasicAuth(clientID, secret)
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

// authorizeDirect は認可の要求を、PAR を通さずに送る（認可の口そのものの検査に使う）。
func (r *rig) authorizeDirect(q url.Values) *http.Response {
	r.t.Helper()
	resp, err := r.c.Get(r.ts.URL + "/oauth2/authorize?" + q.Encode())
	if err != nil {
		r.t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return resp
}

// follow は、リダイレクトの先（続き）を1回たどる。
func (r *rig) follow(resp *http.Response) *http.Response {
	r.t.Helper()
	loc := resp.Header.Get("Location")
	if loc == "" {
		r.t.Fatalf("no Location (status %d)", resp.StatusCode)
	}
	u, err := url.Parse(loc)
	if err != nil {
		r.t.Fatal(err)
	}
	if !u.IsAbs() {
		loc = r.ts.URL + loc
	}
	next, err := r.c.Get(loc)
	if err != nil {
		r.t.Fatal(err)
	}
	io.Copy(io.Discard, next.Body)
	next.Body.Close()
	return next
}

// followAgreed は続きをたどり、同意の画面に着いたら許して（SPA の代役）、認可の結果の URL を Location に入れて返す。
func (r *rig) followAgreed(resp *http.Response) *http.Response {
	r.t.Helper()
	next := r.follow(resp)
	_, id, ok := strings.Cut(next.Header.Get("Location"), "/consent?id=")
	if !ok {
		return next
	}
	redirect, err := r.f.Svc.FinishConsent(context.Background(), uuid.MustParse(id), r.f.Session.Login, true)
	if err != nil {
		r.t.Fatal(err)
	}
	next.Header.Set("Location", redirect)
	return next
}

// token は /oauth2/token に送る。secret が空なら認証なし（公開クライアント）。
func (r *rig) token(clientID, secret string, form url.Values) (int, map[string]any) {
	r.t.Helper()
	req, _ := http.NewRequest("POST", r.ts.URL+"/oauth2/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if secret != "" {
		req.SetBasicAuth(clientID, secret)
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

func authQuery(clientID string, scope string, challenge, method string) url.Values {
	return url.Values{"client_id": {clientID}, "redirect_uri": {rpRedirect}, "response_type": {"code"}, "scope": {scope},
		"state": {"st-1"}, "nonce": {"n-1"}, "code_challenge": {challenge}, "code_challenge_method": {method}}
}

// codeOf は成功のリダイレクトから code と state と iss を読む。
func codeOf(t *testing.T, resp *http.Response) (code, state, iss string) {
	t.Helper()
	loc := resp.Header.Get("Location")
	if !strings.HasPrefix(loc, rpRedirect+"?") {
		t.Fatalf("redirect = %q, want %s?...", loc, rpRedirect)
	}
	u, _ := url.Parse(loc)
	return u.Query().Get("code"), u.Query().Get("state"), u.Query().Get("iss")
}

// jwtParts は JWT のヘッダと中身。
func jwtParts(t *testing.T, tok string) (header, claims map[string]any) {
	t.Helper()
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatalf("not a JWT")
	}
	for i, dst := range []*map[string]any{&header, &claims} {
		b, err := base64.RawURLEncoding.DecodeString(parts[i])
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, dst); err != nil {
			t.Fatal(err)
		}
	}
	return header, claims
}

// verifySig は JWT の署名を、JWKS の公開鍵で確かめる（ES256。06-FR-10・12）。
func (r *rig) verifySig(tok string) {
	r.t.Helper()
	resp, err := r.c.Get(r.ts.URL + "/oauth2/jwks")
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	var set jose.JSONWebKeySet
	if err := json.NewDecoder(resp.Body).Decode(&set); err != nil {
		r.t.Fatal(err)
	}
	obj, err := jose.ParseSigned(tok, []jose.SignatureAlgorithm{jose.ES256})
	if err != nil {
		r.t.Fatalf("parse: %v", err)
	}
	kid := obj.Signatures[0].Header.KeyID
	keys := set.Key(kid)
	if len(keys) != 1 {
		r.t.Fatalf("kid %q not in JWKS", kid)
	}
	if _, err := obj.Verify(keys[0].Key); err != nil {
		r.t.Fatalf("signature: %v", err)
	}
}

// TestAuthorizationCodeFlowWithPKCE は、全体の流れ（認可・続き・トークン・UserInfo）と、ID トークンの中身を確かめる。
func TestAuthorizationCodeFlowWithPKCE(t *testing.T) {
	runCodeFlow(t, newRig(t))
}

// TestAuthorizationCodeFlowSplitOrigin は、発行者（accounts.）と SPA（hr.）の origin を分けても、全体の流れが通ることを確かめる。
// 発行者・iss・ID トークンの aud 以外の場所に、SPA の origin が混ざらないことも見る。
func TestAuthorizationCodeFlowSplitOrigin(t *testing.T) {
	runCodeFlow(t, newRigWith(t, splitIssuer, splitSPA))
}

// runCodeFlow は、認可・続き・トークン・UserInfo までの流れを、rig の発行者で確かめる。
func runCodeFlow(t *testing.T, r *rig) {
	t.Helper()
	issuer := r.issuer
	dual := r.f.CreateClient(app.ClientInput{ID: "vote-app", Name: "投票", Kind: domain.KindConfidential, FirstParty: true, RedirectURIs: []string{rpRedirect},
		AllowedScopes: []string{"openid", "profile", "email"}, AccessTokenTTL: 10 * time.Minute})
	secret := r.takeSecret(dual)
	r.secrets["vote-app"] = secret
	r.f.LoginAAL2(r.f.Member)

	resp := r.authorize(authQuery("vote-app", "openid profile email", challenge(verifier), "S256"))
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("authorize = %d", resp.StatusCode)
	}
	code, state, iss := codeOf(t, r.followAgreed(resp))
	if state != "st-1" || iss != issuer || code == "" {
		t.Fatalf("state=%q iss=%q code=%q", state, iss, code)
	}

	status, body := r.token("vote-app", secret, url.Values{"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {rpRedirect}, "code_verifier": {verifier}})
	if status != http.StatusOK {
		t.Fatalf("token = %d %v", status, body)
	}
	idTok, _ := body["id_token"].(string)
	access, _ := body["access_token"].(string)
	if idTok == "" || access == "" || body["token_type"] != "Bearer" {
		t.Fatalf("token response = %v", body)
	}
	if body["scope"] != "openid profile email" {
		t.Fatalf("scope = %v", body["scope"])
	}

	// ID トークン: 署名（JWKS）・iss・aud・exp 5分・nonce・auth_time・amr・acr・sid・sub
	r.verifySig(idTok)
	hdr, c := jwtParts(t, idTok)
	if hdr["alg"] != "ES256" {
		t.Fatalf("id token alg = %v", hdr["alg"])
	}
	if c["iss"] != issuer || c["nonce"] != "n-1" || c["sub"] != r.f.Member.String() {
		t.Fatalf("id token claims = %v", c)
	}
	if aud, _ := c["aud"].([]any); len(aud) != 1 || aud[0] != "vote-app" {
		t.Fatalf("aud = %v", c["aud"])
	}
	iat, exp := c["iat"].(float64), c["exp"].(float64)
	if exp-iat < 299 || exp-iat > 301 {
		t.Fatalf("id token lifetime = %v seconds, want 300", exp-iat)
	}
	if c["auth_time"] == nil || c["acr"] != "aal2" || c["sid"] == nil || c["amr"] == nil {
		t.Fatalf("id token missing auth claims: %v", c)
	}
	if c["email"] != "member@example.test" || c["email_verified"] != true || c["name"] != "山田 太郎" {
		t.Fatalf("profile/email claims = %v", c)
	}

	// アクセストークン: typ は at+jwt、ES256、10分まで
	ahdr, ac := jwtParts(t, access)
	if ahdr["typ"] != "at+jwt" || ahdr["alg"] != "ES256" {
		t.Fatalf("access token header = %v", ahdr)
	}
	r.verifySig(access)
	if ac["iss"] != issuer || ac["client_id"] != "vote-app" || ac["scope"] != "openid profile email" {
		t.Fatalf("access token claims = %v", ac)
	}
	if d := ac["exp"].(float64) - ac["iat"].(float64); d > 600 || d <= 0 {
		t.Fatalf("access token lifetime = %v", d)
	}

	// UserInfo（アクセストークン）
	req, _ := http.NewRequest("GET", r.ts.URL+"/oauth2/userinfo", nil)
	req.Header.Set("Authorization", "Bearer "+access)
	resp2, err := r.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	var ui map[string]any
	_ = json.NewDecoder(resp2.Body).Decode(&ui)
	if resp2.StatusCode != http.StatusOK || ui["sub"] != r.f.Member.String() || ui["email"] != "member@example.test" {
		t.Fatalf("userinfo = %d %v", resp2.StatusCode, ui)
	}
}

// takeSecret は承認された機密クライアントの秘密を、申請した人として一度だけ取り出す。
func (r *rig) takeSecret(dual uuid.UUID) string {
	r.t.Helper()
	_, secret, err := r.f.Svc.TakeClientSecret(context.Background(), port.Caller{PersonID: r.f.Admin}, dual)
	if err != nil {
		r.t.Fatal(err)
	}
	return secret
}
