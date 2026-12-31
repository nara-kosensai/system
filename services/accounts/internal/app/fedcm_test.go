package app

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/services/accounts/internal/config"
	"github.com/fumikun/hr/services/accounts/internal/identity/adapter/in/web"
	oidchttp "github.com/fumikun/hr/services/accounts/internal/oidc/adapter/in/http"
	oidcapp "github.com/fumikun/hr/services/accounts/internal/oidc/app"
	oidcdomain "github.com/fumikun/hr/services/accounts/internal/oidc/domain"
	"github.com/fumikun/hr/services/accounts/internal/oidc/oidctest"
)

const (
	fedIssuer   = "https://accounts.example.test"
	fedRPOrigin = "https://rp.example.test"
	fedRedirect = "https://rp.example.test/cb"
	fedVerifier = "fedcm-verifier-0123456789-abcdefghijklmnopqrstuvwxyz"
	fedNonce    = "n-123"
)

// fedRig は IdP（OIDC と FedCM の入口を、本番と同じ順のミドルウェアで包んだもの）と、RP の代役。
type fedRig struct {
	t      *testing.T
	f      *oidctest.Fixture
	ts     *httptest.Server
	c      *http.Client
	member uuid.UUID
}

func newFedRig(t *testing.T) *fedRig {
	t.Helper()
	f := oidctest.New(t, true)
	f.Svc.Origin = fedIssuer
	cfg := &config.Config{IDPublicOrigin: fedIssuer}
	fed := ProvideFedCM(f.Svc, f.Session, f.Audit, f.Dir, cfg)
	oidcH, err := oidchttp.New(f.Svc, fedIssuer, fedIssuer, nil)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	oidcH.Register(mux)
	ProvideFedCMHTTP(fed, cfg, nil).Register(mux)
	ts := httptest.NewServer(refuseCrossSite(web.SetLogin("__Host-hr_session")(mux)))
	t.Cleanup(ts.Close)
	r := &fedRig{t: t, f: f, ts: ts, c: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	r.member = f.Member
	f.LoginAAL2(r.member)
	f.CreateClient(oidcapp.ClientInput{ID: "rp-demo", Name: "デモ", Kind: oidcdomain.KindPublic, RedirectURIs: []string{fedRedirect},
		AllowedScopes: []string{"openid", "profile", "email", "offline_access"}, AccessTokenTTL: 5 * time.Minute,
		FedCMOrigins: []string{fedRPOrigin}})
	f.CreateClient(oidcapp.ClientInput{ID: "rp-first", Name: "内部", Kind: oidcdomain.KindPublic, FirstParty: true,
		RedirectURIs: []string{"https://first.example.test/cb"}, AllowedScopes: []string{"openid", "profile", "email"},
		AccessTokenTTL: 5 * time.Minute, FedCMOrigins: []string{"https://first.example.test"}})
	f.CreateClient(oidcapp.ClientInput{ID: "rp-plain", Name: "FedCM なし", Kind: oidcdomain.KindPublic,
		RedirectURIs: []string{"https://plain.example.test/cb"}, AllowedScopes: []string{"openid"}, AccessTokenTTL: 5 * time.Minute})
	return r
}

// do は要求を送り、状態・JSON の本文・応答のヘッダーを返す。
func (r *fedRig) do(method, path string, hdr http.Header, form url.Values) (int, map[string]any, http.Header) {
	r.t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, r.ts.URL+path, body)
	if err != nil {
		r.t.Fatal(err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	resp, err := r.c.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out, resp.Header
}

// webID は FedCM の要求の見た目（RP のオリジンからの、別サイトの webidentity の要求）。
func webID(origin string) http.Header {
	h := http.Header{}
	h.Set("Sec-Fetch-Dest", "webidentity")
	h.Set("Sec-Fetch-Site", "cross-site")
	if origin != "" {
		h.Set("Origin", origin)
	}
	return h
}

func fedChallenge(v string) string {
	sum := sha256.Sum256([]byte(v))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// fedParams は RP が FedCM の params に載せる値（PKCE・戻り先・スコープ）。
func fedParams(scope string) map[string]any {
	return map[string]any{"code_challenge": fedChallenge(fedVerifier), "code_challenge_method": "S256",
		"redirect_uri": fedRedirect, "scope": scope}
}

// assertion は id_assertion を、フォームの形で送る（FedCM の仕様どおり）。
func (r *fedRig) assertion(origin, account, client, nonce string, params map[string]any, disclosure bool) (int, map[string]any) {
	r.t.Helper()
	pj := ""
	if params != nil {
		b, _ := json.Marshal(params)
		pj = string(b)
	}
	form := url.Values{"account_id": {account}, "client_id": {client}, "nonce": {nonce},
		"disclosure_text_shown": {strconv.FormatBool(disclosure)}, "params": {pj}}
	st, body, _ := r.do("POST", "/fedcm/assertion", webID(origin), form)
	return st, body
}

func (r *fedRig) approved(t *testing.T) []string {
	t.Helper()
	st, body, _ := r.do("GET", "/fedcm/accounts", webID(fedRPOrigin), nil)
	if st != http.StatusOK {
		t.Fatalf("accounts = %d %v", st, body)
	}
	accs, _ := body["accounts"].([]any)
	if len(accs) != 1 {
		t.Fatalf("accounts = %v", body)
	}
	raw, _ := accs[0].(map[string]any)["approved_clients"].([]any)
	var out []string
	for _, v := range raw {
		out = append(out, v.(string))
	}
	return out
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func TestFedCMConfigAndWellKnown(t *testing.T) {
	r := newFedRig(t)
	st, body, h := r.do("GET", "/.well-known/web-identity", nil, nil)
	if st != http.StatusOK || len(body["provider_urls"].([]any)) != 1 || body["provider_urls"].([]any)[0] != fedIssuer+"/fedcm/config.json" {
		t.Fatalf("well-known = %d %v", st, body)
	}
	// ブラウザは RP のページから別オリジンとして読む。CORP が same-origin だと FedCM が止まる
	if got := h.Get("Cross-Origin-Resource-Policy"); got != "cross-origin" {
		t.Fatalf("well-known CORP = %q", got)
	}
	st, body, h = r.do("GET", "/fedcm/config.json", nil, nil)
	if st != http.StatusOK {
		t.Fatalf("config = %d", st)
	}
	if got := h.Get("Cross-Origin-Resource-Policy"); got != "cross-origin" {
		t.Fatalf("config CORP = %q", got)
	}
	want := map[string]string{
		"accounts_endpoint":     fedIssuer + "/fedcm/accounts",
		"id_assertion_endpoint": fedIssuer + "/fedcm/assertion",
		"login_url":             "/login?fedcm=1",
		"disconnect_endpoint":   fedIssuer + "/fedcm/disconnect",
	}
	for k, v := range want {
		if body[k] != v {
			t.Errorf("config %s = %v, want %s", k, body[k], v)
		}
	}
	if _, ok := body["branding"].(map[string]any)["background_color"]; !ok {
		t.Errorf("branding missing: %v", body)
	}
}

func TestFedCMAccountsGuards(t *testing.T) {
	r := newFedRig(t)
	// Sec-Fetch-Dest がなければ 403（ブラウザの FedCM の要求ではない）
	if st, _, _ := r.do("GET", "/fedcm/accounts", http.Header{"Origin": {fedRPOrigin}}, nil); st != http.StatusForbidden {
		t.Fatalf("without webidentity = %d, want 403", st)
	}
	r.f.Session.Set(nil)
	if st, _, _ := r.do("GET", "/fedcm/accounts", webID(fedRPOrigin), nil); st != http.StatusUnauthorized {
		t.Fatalf("logged out = %d, want 401", st)
	}
	r.f.LoginAAL2(r.member)
	// 同意の前は、公式アプリも外部のアプリも出ない
	got := r.approved(t)
	if contains(got, "rp-first") || contains(got, "rp-demo") || contains(got, "rp-plain") {
		t.Fatalf("approved before consent = %v", got)
	}
	// 許可オリジンの RP には、資格情報つきの CORS の応答を返す
	_, _, h := r.do("GET", "/fedcm/accounts", webID(fedRPOrigin), nil)
	if h.Get("Access-Control-Allow-Origin") != fedRPOrigin || h.Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatalf("cors headers = %v", h)
	}
	_, _, h = r.do("GET", "/fedcm/accounts", webID("https://evil.example.test"), nil)
	if h.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("CORS for an unknown origin = %q", h.Get("Access-Control-Allow-Origin"))
	}
}

func TestFedCMAssertionRejections(t *testing.T) {
	r := newFedRig(t)
	acct := r.member.String()
	noWebID := http.Header{"Origin": {fedRPOrigin}}
	bad := func(mut func(p map[string]any)) map[string]any {
		p := fedParams("openid profile email")
		mut(p)
		return p
	}
	cases := []struct {
		name   string
		status int
		run    func() int
	}{
		{"no Sec-Fetch-Dest", http.StatusForbidden, func() int {
			st, _, _ := r.do("POST", "/fedcm/assertion", noWebID, url.Values{"account_id": {acct}, "client_id": {"rp-demo"}})
			return st
		}},
		{"unknown origin", http.StatusForbidden, func() int {
			st, _ := r.assertion("https://evil.example.test", acct, "rp-demo", fedNonce, fedParams("openid"), true)
			return st
		}},
		{"no Origin", http.StatusForbidden, func() int {
			st, _ := r.assertion("", acct, "rp-demo", fedNonce, fedParams("openid"), true)
			return st
		}},
		{"unknown client", http.StatusForbidden, func() int {
			st, _ := r.assertion(fedRPOrigin, acct, "nope", fedNonce, fedParams("openid"), true)
			return st
		}},
		{"client without FedCM origins", http.StatusForbidden, func() int {
			st, _ := r.assertion("https://plain.example.test", acct, "rp-plain", fedNonce, fedParams("openid"), true)
			return st
		}},
		{"missing code_challenge", http.StatusBadRequest, func() int {
			st, _ := r.assertion(fedRPOrigin, acct, "rp-demo", fedNonce, bad(func(p map[string]any) { delete(p, "code_challenge") }), true)
			return st
		}},
		{"code_challenge_method not S256", http.StatusBadRequest, func() int {
			st, _ := r.assertion(fedRPOrigin, acct, "rp-demo", fedNonce, bad(func(p map[string]any) { p["code_challenge_method"] = "plain" }), true)
			return st
		}},
		{"unregistered redirect_uri", http.StatusBadRequest, func() int {
			st, _ := r.assertion(fedRPOrigin, acct, "rp-demo", fedNonce, bad(func(p map[string]any) { p["redirect_uri"] = "https://evil.example.test/cb" }), true)
			return st
		}},
		{"params missing", http.StatusBadRequest, func() int {
			st, _ := r.assertion(fedRPOrigin, acct, "rp-demo", fedNonce, nil, true)
			return st
		}},
		{"another account", http.StatusUnauthorized, func() int {
			st, _ := r.assertion(fedRPOrigin, uuid.New().String(), "rp-demo", fedNonce, fedParams("openid"), true)
			return st
		}},
		{"not signed in", http.StatusUnauthorized, func() int {
			r.f.Session.Set(nil)
			defer r.f.LoginAAL2(r.member)
			st, _ := r.assertion(fedRPOrigin, acct, "rp-demo", fedNonce, fedParams("openid"), true)
			return st
		}},
	}
	for _, c := range cases {
		if got := c.run(); got != c.status {
			t.Errorf("%s: status %d, want %d", c.name, got, c.status)
		}
	}
}

func TestFedCMAssertionIssuesCodeThatTokenEndpointExchanges(t *testing.T) {
	r := newFedRig(t)
	st, body := r.assertion(fedRPOrigin, r.member.String(), "rp-demo", fedNonce, fedParams("openid profile email"), true)
	code, _ := body["token"].(string)
	if st != http.StatusOK || code == "" {
		t.Fatalf("assertion = %d %v", st, body)
	}
	// RP のサーバーが、PKCE と同じ redirect_uri で、ふつうの認可コードと同じトークンの交換をする（07-FR-06）
	// 公開のクライアントは DPoP の証明を付ける（06-FR-14）。RP のライブラリ・サーバーの側の仕事
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	proof := dpopProof(t, key, fedIssuer+"/oauth2/token")
	st, tok, _ := r.do("POST", "/oauth2/token", http.Header{"DPoP": {proof}}, url.Values{"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {fedRedirect}, "code_verifier": {fedVerifier}, "client_id": {"rp-demo"}})
	if st != http.StatusOK || tok["access_token"] == nil || tok["id_token"] == nil {
		t.Fatalf("token exchange = %d %v", st, tok)
	}
	claims := jwtClaims(t, tok["id_token"].(string))
	if claims["nonce"] != fedNonce || claims["sub"] == nil {
		t.Fatalf("id_token claims = %v", claims)
	}
	// 同じコードは二度使えない
	if st, _, _ := r.do("POST", "/oauth2/token", http.Header{"DPoP": {dpopProof(t, key, fedIssuer+"/oauth2/token")}}, url.Values{"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {fedRedirect}, "code_verifier": {fedVerifier}, "client_id": {"rp-demo"}}); st == http.StatusOK {
		t.Fatal("the code was redeemed twice")
	}
	// 開示のあとは同意が保存されている（approved_clients に入る）
	if !contains(r.approved(t), "rp-demo") {
		t.Fatalf("consent was not stored: %v", r.approved(t))
	}
	if !auditHas(r.f, "fedcm.assertion", "success") {
		t.Fatal("no fedcm.assertion success record")
	}
}

func TestFedCMContinueOnWithoutDisclosureOrWithBroadScope(t *testing.T) {
	r := newFedRig(t)
	// 開示なし: 同意の画面へ（同意は保存しない）
	st, body := r.assertion(fedRPOrigin, r.member.String(), "rp-demo", fedNonce, fedParams("openid profile email"), false)
	if st != http.StatusOK || !strings.HasPrefix(body["continue_on"].(string), fedIssuer+"/consent?fedcm=1&id=") || body["token"] != nil {
		t.Fatalf("no disclosure = %d %v", st, body)
	}
	if contains(r.approved(t), "rp-demo") {
		t.Fatal("consent was stored without disclosure")
	}
	// 基本の外のスコープ（offline_access）: 開示があっても同意の画面へ
	st, body = r.assertion(fedRPOrigin, r.member.String(), "rp-demo", fedNonce, fedParams("openid offline_access"), true)
	if st != http.StatusOK || body["continue_on"] == nil {
		t.Fatalf("broad scope = %d %v", st, body)
	}
}

func TestFedCMDisconnectRevokesConsent(t *testing.T) {
	r := newFedRig(t)
	if st, _ := r.assertion(fedRPOrigin, r.member.String(), "rp-demo", fedNonce, fedParams("openid profile email"), true); st != http.StatusOK {
		t.Fatalf("assertion = %d", st)
	}
	if !contains(r.approved(t), "rp-demo") {
		t.Fatal("precondition: consent")
	}
	// 別の Origin からは取り消せない
	if st, _, _ := r.do("POST", "/fedcm/disconnect", webID("https://evil.example.test"), url.Values{"account_id": {r.member.String()}, "client_id": {"rp-demo"}}); st != http.StatusForbidden {
		t.Fatalf("disconnect from another origin = %d", st)
	}
	st, body, _ := r.do("POST", "/fedcm/disconnect", webID(fedRPOrigin), url.Values{"account_id": {r.member.String()}, "client_id": {"rp-demo"}})
	if st != http.StatusOK || body["account_id"] != r.member.String() {
		t.Fatalf("disconnect = %d %v", st, body)
	}
	if contains(r.approved(t), "rp-demo") {
		t.Fatal("consent was not revoked")
	}
	// 次回は同意が求められる（開示があっても、同意の画面へ。開示がなければ同じ）
	if st, body := r.assertion(fedRPOrigin, r.member.String(), "rp-demo", fedNonce, fedParams("openid profile email"), false); st != http.StatusOK || body["continue_on"] == nil {
		t.Fatalf("after disconnect = %d %v", st, body)
	}
	// 取り消しは何度してもよい
	if st, _, _ := r.do("POST", "/fedcm/disconnect", webID(fedRPOrigin), url.Values{"account_id": {r.member.String()}, "client_id": {"rp-demo"}}); st != http.StatusOK {
		t.Fatalf("second disconnect = %d", st)
	}
}

func TestCrossSiteRequestsAreRefusedOnSessionRoutes(t *testing.T) {
	r := newFedRig(t)
	cross := func(method, path, mode string) int {
		h := http.Header{"Sec-Fetch-Site": {"cross-site"}}
		if mode != "" {
			h.Set("Sec-Fetch-Mode", mode)
		}
		st, _, _ := r.do(method, path, h, url.Values{})
		return st
	}
	if st := cross("POST", "/oauth2/end_session", "navigate"); st != http.StatusForbidden {
		t.Errorf("cross-site POST end_session = %d, want 403", st)
	}
	if st := cross("POST", "/oauth2/authorize", "navigate"); st != http.StatusForbidden {
		t.Errorf("cross-site POST authorize = %d, want 403", st)
	}
	if st := cross("GET", "/oauth2/end_session", "no-cors"); st != http.StatusForbidden {
		t.Errorf("cross-site subresource GET end_session = %d, want 403", st)
	}
	if st := cross("GET", "/oauth2/end_session", "navigate"); st == http.StatusForbidden {
		t.Errorf("cross-site top-level GET end_session was refused")
	}
}

// TestCSRFStillRejectsCrossSitePOSTToAPI は、FedCM の例外で /api/v1 の CSRF の検査が外れていないことを確かめる。
func TestCSRFStillRejectsCrossSitePOSTToAPI(t *testing.T) {
	r := newFedRig(t)
	cfg := &config.Config{IDPublicOrigin: fedIssuer, BodyLimitBytes: 1 << 20}
	rules, err := ProvideOpRules()
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := newAPIHandler(cfg, slog.Default(), &APIServer{}, rules, nil, r.f.Svc)
	for _, path := range []string{"/api/v1/auth/logout", "/api/v1/me/passkeys"} {
		req := httptest.NewRequest("POST", path, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		rec := httptest.NewRecorder()
		pub.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("cross-site POST %s = %d, want 403", path, rec.Code)
		}
	}
}

// auditHas は、操作の記録に（action, result）があるかを返す。
func auditHas(f *oidctest.Fixture, action, result string) bool {
	var _ auditport.Event
	for _, e := range f.Audit.Events {
		if e.Action == action && e.Result == result {
			return true
		}
	}
	return false
}

// dpopProof は DPoP の証明（ES256・typ dpop+jwt・jwk を埋める）。
func dpopProof(t *testing.T, key *ecdsa.PrivateKey, htu string) string {
	t.Helper()
	jwk := jose.JSONWebKey{Key: &key.PublicKey, Algorithm: "ES256"}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: key},
		(&jose.SignerOptions{}).WithType("dpop+jwt").WithHeader("jwk", jwk.Public()))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(map[string]any{"jti": uuid.NewString(), "htm": "POST", "htu": htu, "iat": time.Now().Unix()})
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

// jwtClaims は JWT の中身（検証はしない。署名の検証は token の試験が行う）。
func jwtClaims(t *testing.T, jwt string) map[string]any {
	t.Helper()
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		t.Fatalf("not a JWT")
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// TestCrossSiteAllowlist は、別サイトからの要求を許可の一覧の形だけ通すことを確かめる。
func TestCrossSiteAllowlist(t *testing.T) {
	h := refuseCrossSite(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	cases := []struct {
		method, path, site, mode string
		want                     int
	}{
		{"POST", "/api/v1/me/sessions", "cross-site", "cors", http.StatusForbidden},
		{"GET", "/api/v1/me", "cross-site", "no-cors", http.StatusForbidden},
		{"GET", "/saml/pending/x", "cross-site", "cors", http.StatusForbidden},
		{"POST", "/oauth2/authorize", "cross-site", "navigate", http.StatusForbidden},
		{"POST", "/oauth2/end_session", "cross-site", "navigate", http.StatusForbidden},
		{"GET", "/oauth2/end_session", "cross-site", "no-cors", http.StatusForbidden},
		{"GET", "/oauth2/authorize", "cross-site", "navigate", http.StatusNoContent},
		{"GET", "/oauth2/end_session", "cross-site", "navigate", http.StatusNoContent},
		{"POST", "/saml/sso", "cross-site", "navigate", http.StatusNoContent},
		{"POST", "/oauth2/token", "cross-site", "cors", http.StatusNoContent},
		{"GET", "/fedcm/accounts", "cross-site", "no-cors", http.StatusNoContent},
		{"POST", "/api/v1/me/sessions", "same-origin", "cors", http.StatusNoContent},
		{"POST", "/api/v1/internal/x", "", "", http.StatusNoContent},
	}
	for _, c := range cases {
		r := httptest.NewRequest(c.method, c.path, nil)
		if c.site != "" {
			r.Header.Set("Sec-Fetch-Site", c.site)
			r.Header.Set("Sec-Fetch-Mode", c.mode)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s %s site=%s mode=%s: %d, want %d", c.method, c.path, c.site, c.mode, w.Code, c.want)
		}
	}
}

// fedPushed は PAR で送った要求の request_uri を作る（KOS が FedCM の前に、private_key_jwt で PAR に送る形）。
func (r *fedRig) fedPushed(t *testing.T, client, nonce string) string {
	t.Helper()
	q := url.Values{"response_type": {"code"}, "client_id": {client}, "redirect_uri": {fedRedirect},
		"scope": {"openid profile email"}, "nonce": {nonce}, "code_challenge": {fedChallenge(fedVerifier)},
		"code_challenge_method": {"S256"}}
	uri, _, err := r.f.Svc.PushRequest(context.Background(), client, q.Encode())
	if err != nil {
		t.Fatalf("push: %v", err)
	}
	return uri
}

// TestFedCMPushedRequestForConfidentialClient は、PAR を要るクライアント（機密）が、PAR で送った要求だけで FedCM を使えることを確かめる。
// 直接の params（PAR を通さない）は断る（06-FR-03）。request_uri は一度だけ使える。nonce は PAR と一致すること。
func TestFedCMPushedRequestForConfidentialClient(t *testing.T) {
	r := newFedRig(t)
	r.f.CreateClient(oidcapp.ClientInput{ID: "rp-conf", Name: "機密", Kind: oidcdomain.KindConfidential, FirstParty: true,
		RedirectURIs: []string{fedRedirect}, AllowedScopes: []string{"openid", "profile", "email"}, AccessTokenTTL: 5 * time.Minute,
		FedCMOrigins: []string{fedRPOrigin}})
	acct := r.member.String()
	// 直接の params は、PAR を要るクライアントには使えない
	if st, _ := r.assertion(fedRPOrigin, acct, "rp-conf", fedNonce, fedParams("openid profile email"), true); st != http.StatusBadRequest {
		t.Fatalf("direct params for a PAR client = %d, want 400", st)
	}
	ru := r.fedPushed(t, "rp-conf", fedNonce)
	// nonce が PAR と違えば断る
	if st, _ := r.assertion(fedRPOrigin, acct, "rp-conf", "other-nonce", map[string]any{"request_uri": ru}, true); st != http.StatusBadRequest {
		t.Fatalf("nonce mismatch = %d, want 400", st)
	}
	// 公式アプリの初回は、ブラウザの開示があっても同意の画面へ送る（公式の印を見せるため）。同意は保存しない
	ru = r.fedPushed(t, "rp-conf", fedNonce)
	st, body := r.assertion(fedRPOrigin, acct, "rp-conf", fedNonce, map[string]any{"request_uri": ru}, true)
	next, _ := body["continue_on"].(string)
	id, ok := strings.CutPrefix(next, fedIssuer+"/consent?fedcm=1&id=")
	if st != http.StatusOK || !ok || body["token"] != nil || contains(r.approved(t), "rp-conf") {
		t.Fatalf("official first use = %d %v, want the consent screen", st, body)
	}
	if _, err := r.f.Svc.FinishConsent(context.Background(), uuid.MustParse(id), r.f.Session.Login, true); err != nil {
		t.Fatal(err)
	}
	if !contains(r.approved(t), "rp-conf") {
		t.Fatal("official client is not approved after consent")
	}
	// 同じ request_uri は、最初の一度で使い切る（その後は断る）
	ru = r.fedPushed(t, "rp-conf", fedNonce)
	st, body = r.assertion(fedRPOrigin, acct, "rp-conf", fedNonce, map[string]any{"request_uri": ru}, true)
	if st != http.StatusOK || body["token"] == nil {
		t.Fatalf("pushed assertion = %d %v", st, body)
	}
	if st, _ := r.assertion(fedRPOrigin, acct, "rp-conf", fedNonce, map[string]any{"request_uri": ru}, true); st != http.StatusBadRequest {
		t.Fatalf("reused request_uri = %d, want 400", st)
	}
	// 別のクライアントの request_uri は使えない（押し付けたクライアントと一致すること）
	ru = r.fedPushed(t, "rp-conf", fedNonce)
	if st, _ := r.assertion(fedRPOrigin, acct, "rp-demo", fedNonce, map[string]any{"request_uri": ru}, true); st != http.StatusBadRequest {
		t.Fatalf("request_uri of another client = %d, want 400", st)
	}
}

// TestFedCMPushedCodeExchangesWithPKCE は、PAR の要求から出た認可コードが、PAR の code_challenge と redirect_uri で交換できることを確かめる。
func TestFedCMPushedCodeExchangesWithPKCE(t *testing.T) {
	r := newFedRig(t)
	issue := func() string {
		ru := r.fedPushed(t, "rp-demo", fedNonce)
		st, body := r.assertion(fedRPOrigin, r.member.String(), "rp-demo", fedNonce, map[string]any{"request_uri": ru}, true)
		code, _ := body["token"].(string)
		if st != http.StatusOK || code == "" {
			t.Fatalf("pushed assertion = %d %v", st, body)
		}
		return code
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	// 検証者が違えば、交換は通らない（コードは code_challenge に結び付いている）。失敗した交換でもコードは使い切る
	bad := issue()
	if st, _, _ := r.do("POST", "/oauth2/token", http.Header{"DPoP": {dpopProof(t, key, fedIssuer+"/oauth2/token")}}, url.Values{"grant_type": {"authorization_code"}, "code": {bad},
		"redirect_uri": {fedRedirect}, "code_verifier": {"wrong-verifier-0123456789-abcdefghijklmnopqrstuvwxyz"}, "client_id": {"rp-demo"}}); st == http.StatusOK {
		t.Fatal("code exchanged with a wrong verifier")
	}
	code := issue()
	st, tok, _ := r.do("POST", "/oauth2/token", http.Header{"DPoP": {dpopProof(t, key, fedIssuer+"/oauth2/token")}}, url.Values{"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {fedRedirect}, "code_verifier": {fedVerifier}, "client_id": {"rp-demo"}})
	if st != http.StatusOK || tok["id_token"] == nil {
		t.Fatalf("token exchange = %d %v", st, tok)
	}
	if claims := jwtClaims(t, tok["id_token"].(string)); claims["nonce"] != fedNonce {
		t.Fatalf("nonce = %v", claims["nonce"])
	}
}

// id_assertion の成功の応答は Set-Login: logged-in（Login Status API・07-FR-09）。失敗の応答には付けない。
func TestFedCMAssertionSetsLoggedInOnSuccessOnly(t *testing.T) {
	r := newFedRig(t)
	form := url.Values{"account_id": {r.member.String()}, "client_id": {"rp-demo"}, "nonce": {fedNonce},
		"disclosure_text_shown": {"true"}}
	b, _ := json.Marshal(fedParams("openid profile email"))
	form.Set("params", string(b))
	st, body, hdr := r.do("POST", "/fedcm/assertion", webID(fedRPOrigin), form)
	if st != http.StatusOK || body["token"] == nil {
		t.Fatalf("assertion = %d %v", st, body)
	}
	if got := hdr.Get("Set-Login"); got != "logged-in" {
		t.Fatalf("Set-Login = %q, want logged-in", got)
	}
	// 許可されていないオリジンは断る。その応答に Set-Login は付けない
	st, _, hdr = r.do("POST", "/fedcm/assertion", webID("https://evil.example.test"), form)
	if st == http.StatusOK {
		t.Fatalf("assertion from a foreign origin = %d, want a refusal", st)
	}
	if got := hdr.Get("Set-Login"); got != "" {
		t.Fatalf("Set-Login on a refusal = %q, want none", got)
	}
}
