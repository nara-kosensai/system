package http_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/fumikun/hr/services/accounts/internal/oidc/app"
	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
)

func registerConfidential(r *rig, id string, scopes ...string) string {
	dual := r.f.CreateClient(app.ClientInput{ID: id, Name: "試験", Kind: domain.KindConfidential, FirstParty: true, RedirectURIs: []string{rpRedirect},
		AllowedScopes: scopes, AccessTokenTTL: 10 * time.Minute})
	secret := r.takeSecret(dual)
	r.secrets[id] = secret
	return secret
}

// 認可の要求の不正は、登録の redirect_uri へエラーとして返す（PKCE の plain は拒否。06-FR-02）。
func TestPlainPKCERedirectsError(t *testing.T) {
	r := newRig(t)
	registerConfidential(r, "vote-app", "openid")
	r.f.LoginAAL2(r.f.Member)
	resp := r.authorizeDirect(authQuery("vote-app", "openid", challenge(verifier), "plain"))
	loc := resp.Header.Get("Location")
	if !strings.HasPrefix(loc, rpRedirect+"?") || !strings.Contains(loc, "error=invalid_request") {
		t.Fatalf("plain PKCE: status %d location %q", resp.StatusCode, loc)
	}
}

// redirect_uri が登録と一致しなければ、どこへも送らない（開いたリダイレクトにしない。06-FR-04）。
func TestWrongRedirectURINeverRedirects(t *testing.T) {
	r := newRig(t)
	registerConfidential(r, "vote-app", "openid")
	r.f.LoginAAL2(r.f.Member)
	for _, uri := range []string{"https://evil.test/cb", "https://rp.example.test/cb/extra", "https://rp.example.test/cb?x=1"} {
		q := authQuery("vote-app", "openid", challenge(verifier), "S256")
		q.Set("redirect_uri", uri)
		resp := r.authorizeDirect(q)
		if resp.StatusCode != http.StatusBadRequest || resp.Header.Get("Location") != "" {
			t.Fatalf("redirect_uri %s: status %d location %q", uri, resp.StatusCode, resp.Header.Get("Location"))
		}
	}
}

// 未登録のクライアントは認可の画面に入れない（エラーの応答）。
func TestUnknownClientRefused(t *testing.T) {
	r := newRig(t)
	resp := r.authorizeDirect(authQuery("nobody", "openid", challenge(verifier), "S256"))
	if resp.StatusCode != http.StatusBadRequest || resp.Header.Get("Location") != "" {
		t.Fatalf("unknown client: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
}

// prompt=none でログインがなければ、login_required を返す（06-FR-07）。
func TestPromptNoneWithoutSessionReturnsLoginRequired(t *testing.T) {
	r := newRig(t)
	registerConfidential(r, "vote-app", "openid")
	q := authQuery("vote-app", "openid", challenge(verifier), "S256")
	q.Set("prompt", "none")
	resp := r.follow(r.authorize(q))
	loc := resp.Header.Get("Location")
	if !strings.HasPrefix(loc, rpRedirect+"?") || !strings.Contains(loc, "error=login_required") || !strings.Contains(loc, "state=st-1") ||
		!strings.Contains(loc, "iss=") {
		t.Fatalf("prompt=none: status %d location %q", resp.StatusCode, loc)
	}
}

// ログインがあっても、acr_values=aal2 を満たさず prompt=none なら、interaction_required。
func TestPromptNoneNeedingSecondFactorReturnsInteractionRequired(t *testing.T) {
	r := newRig(t)
	registerConfidential(r, "vote-app", "openid")
	r.f.Login(r.f.Member)
	q := authQuery("vote-app", "openid", challenge(verifier), "S256")
	q.Set("prompt", "none")
	q.Set("acr_values", "aal2")
	resp := r.follow(r.authorize(q))
	if loc := resp.Header.Get("Location"); !strings.Contains(loc, "error=interaction_required") {
		t.Fatalf("prompt=none aal2: location %q", loc)
	}
}

// acr_values=aal2 で1要素のセッションなら、2要素目の画面へ送る（06-FR-07）。
func TestAAL2RequestSendsToSecondFactor(t *testing.T) {
	r := newRig(t)
	registerConfidential(r, "vote-app", "openid")
	r.f.Login(r.f.Member)
	q := authQuery("vote-app", "openid", challenge(verifier), "S256")
	q.Set("acr_values", "aal2")
	resp := r.follow(r.authorize(q))
	// ログインの途中の状態がないので、ログインの画面（aal=2）から2つ目の要素でログインし直す
	if loc := resp.Header.Get("Location"); !strings.HasPrefix(loc, "/login?") || !strings.Contains(loc, "aal=2") || !strings.Contains(loc, "next=") {
		t.Fatalf("aal2 step-up: status %d location %q", resp.StatusCode, loc)
	}
}

// 2要素のセッションなら、acr は aal2 になり、そのまま通る。
func TestAAL2SessionIssuesAAL2ACR(t *testing.T) {
	r := newRig(t)
	secret := registerConfidential(r, "vote-app", "openid")
	l := r.f.LoginAAL2(r.f.Member)
	l.AAL, l.AMR = "aal2", []string{"pwd", "otp"}
	q := authQuery("vote-app", "openid", challenge(verifier), "S256")
	q.Set("acr_values", "aal2")
	code, _, _ := codeOf(t, r.followAgreed(r.authorize(q)))
	status, body := r.token("vote-app", secret, url.Values{"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {rpRedirect}, "code_verifier": {verifier}})
	if status != http.StatusOK {
		t.Fatalf("token = %d %v", status, body)
	}
	_, c := jwtParts(t, body["id_token"].(string))
	if c["acr"] != "aal2" || c["amr"] == nil {
		t.Fatalf("acr/amr = %v %v", c["acr"], c["amr"])
	}
}

// PKCE の検証子が違えば、コードは使えない（06-FR-02）。
func TestWrongCodeVerifierRefused(t *testing.T) {
	r := newRig(t)
	secret := registerConfidential(r, "vote-app", "openid")
	r.f.LoginAAL2(r.f.Member)
	code, _, _ := codeOf(t, r.followAgreed(r.authorize(authQuery("vote-app", "openid", challenge(verifier), "S256"))))
	status, body := r.token("vote-app", secret, url.Values{"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {rpRedirect}, "code_verifier": {verifier + "x"}})
	if status != http.StatusBadRequest || body["error"] != "invalid_grant" {
		t.Fatalf("wrong verifier = %d %v", status, body)
	}
}

// 認可コードの再利用は、最初に出したアクセストークンを失効させる（06-FR-06）。HTTP で確かめる。
func TestCodeReuseOverHTTPRevokesAccessToken(t *testing.T) {
	r := newRig(t)
	secret := registerConfidential(r, "vote-app", "openid", "profile")
	r.f.LoginAAL2(r.f.Member)
	code, _, _ := codeOf(t, r.followAgreed(r.authorize(authQuery("vote-app", "openid profile", challenge(verifier), "S256"))))
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {rpRedirect}, "code_verifier": {verifier}}
	status, body := r.token("vote-app", secret, form)
	if status != http.StatusOK {
		t.Fatalf("first exchange = %d %v", status, body)
	}
	access := body["access_token"].(string)

	status2, body2 := r.token("vote-app", secret, form)
	if status2 != http.StatusBadRequest || body2["error"] != "invalid_grant" {
		t.Fatalf("reuse = %d %v", status2, body2)
	}
	req, _ := http.NewRequest("GET", r.ts.URL+"/oauth2/userinfo", nil)
	req.Header.Set("Authorization", "Bearer "+access)
	resp, err := r.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Fatal("access token still works after code reuse")
	}
}

// 期限の切れたコードは使えない（06-FR-06）。
func TestExpiredCodeOverHTTP(t *testing.T) {
	r := newRig(t)
	secret := registerConfidential(r, "vote-app", "openid")
	r.f.LoginAAL2(r.f.Member)
	code, _, _ := codeOf(t, r.followAgreed(r.authorize(authQuery("vote-app", "openid", challenge(verifier), "S256"))))
	if _, err := r.f.Pool.Exec(t.Context(), `UPDATE oidc_code SET expires_at = now() - interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	status, body := r.token("vote-app", secret, url.Values{"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {rpRedirect}, "code_verifier": {verifier}})
	if status != http.StatusBadRequest || body["error"] != "invalid_grant" {
		t.Fatalf("expired code = %d %v", status, body)
	}
}

// 登録にないスコープは黙って落とす。student_number などは、どのスコープでも出ない（06-FR-20・21）。
func TestUnregisteredScopesDroppedAndForbiddenClaimsAbsent(t *testing.T) {
	r := newRig(t)
	secret := registerConfidential(r, "vote-app", "openid", "profile", "email")
	r.f.LoginAAL2(r.f.Member)
	q := authQuery("vote-app", "openid profile email kosensai:roles kosensai:orgs student_number phone_number", challenge(verifier), "S256")
	code, _, _ := codeOf(t, r.followAgreed(r.authorize(q)))
	status, body := r.token("vote-app", secret, url.Values{"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {rpRedirect}, "code_verifier": {verifier}})
	if status != http.StatusOK {
		t.Fatalf("token = %d %v", status, body)
	}
	if body["scope"] != "openid profile email" {
		t.Fatalf("scope = %v, want only the registered ones", body["scope"])
	}
	_, c := jwtParts(t, body["id_token"].(string))
	for _, k := range []string{"student_number", "phone_number", "phone", "health", "health_info", "address", "kosensai:memberships"} {
		if _, ok := c[k]; ok {
			t.Fatalf("forbidden claim %s in id token", k)
		}
	}
}

// 公開クライアントは秘密なしで、PKCE だけで交換できる（06-FR-08）。
// 公開クライアントは PKCE と DPoP（必須。06-FR-14）で交換する。
func TestPublicClientExchangesWithPKCEAndDPoP(t *testing.T) {
	r := newRig(t)
	r.f.CreateClient(app.ClientInput{ID: "spa", Name: "SPA", Kind: domain.KindPublic, FirstParty: true, RedirectURIs: []string{rpRedirect},
		AllowedScopes: []string{"openid"}, AccessTokenTTL: 10 * time.Minute})
	r.f.LoginAAL2(r.f.Member)
	code, _, _ := codeOf(t, r.followAgreed(r.authorize(authQuery("spa", "openid", challenge(verifier), "S256"))))
	proof := dpopProofFor(t, newP256(t), "POST", tokenURL, "pkce-only-1", "")
	status, body, _ := r.do("POST", "/oauth2/token", url.Values{"grant_type": {"authorization_code"}, "client_id": {"spa"}, "code": {code},
		"redirect_uri": {rpRedirect}, "code_verifier": {verifier}}, map[string]string{"DPoP": proof})
	if status != http.StatusOK {
		t.Fatalf("public exchange = %d %v", status, body)
	}
	r.verifySig(body["id_token"].(string))
}

// 機密クライアントの認証が違えば、コードは使えない（秘密の不一致）。
func TestWrongClientSecretRefused(t *testing.T) {
	r := newRig(t)
	registerConfidential(r, "vote-app", "openid")
	r.f.LoginAAL2(r.f.Member)
	code, _, _ := codeOf(t, r.followAgreed(r.authorize(authQuery("vote-app", "openid", challenge(verifier), "S256"))))
	status, body := r.token("vote-app", "not-the-secret", url.Values{"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {rpRedirect}, "code_verifier": {verifier}})
	if status == http.StatusOK {
		t.Fatalf("wrong secret accepted: %v", body)
	}
}

// 認可コードの交換は authorization_code だけ（06-FR-01）。ほかの grant は拒否する。
func TestOnlyAuthorizationCodeGrant(t *testing.T) {
	r := newRig(t)
	secret := registerConfidential(r, "vote-app", "openid")
	status, body := r.token("vote-app", secret, url.Values{"grant_type": {"password"}, "username": {"x"}, "password": {"y"}})
	if status == http.StatusOK || body["error"] != "unsupported_grant_type" {
		t.Fatalf("password grant = %d %v", status, body)
	}
}
