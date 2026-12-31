package http_test

import (
	"net/url"
	"strings"
	"testing"
)

// 2つ目の確認は任意（決定 2026-12-22）。登録のない管理者も、一つの要素（aal1）で認可コードを受け取れる。
func TestAdminWithoutSecondFactorGetsCode(t *testing.T) {
	r := newRig(t)
	secret := registerConfidential(r, "vote-app", "openid")
	r.f.Login(r.f.Admin)
	code, _, _ := codeOf(t, r.followAgreed(r.authorize(authQuery("vote-app", "openid", challenge(verifier), "S256"))))
	if code == "" {
		t.Fatal("no code for an admin with one factor")
	}
	status, body := r.token("vote-app", secret, url.Values{"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {rpRedirect}, "code_verifier": {verifier}})
	if status != 200 {
		t.Fatalf("token = %d %v", status, body)
	}
}

// 一般の人も、登録がなければ一つの要素（aal1）でコードを受け取る。登録の画面へは送らない。
func TestMemberWithoutSecondFactorGetsCode(t *testing.T) {
	r := newRig(t)
	registerConfidential(r, "vote-app", "openid")
	r.f.Login(r.f.Member)
	resp := r.followAgreed(r.authorize(authQuery("vote-app", "openid", challenge(verifier), "S256")))
	loc := resp.Header.Get("Location")
	if strings.HasPrefix(loc, "/settings/security") || !strings.Contains(loc, "code=") {
		t.Fatalf("status %d location %q, want a code and no setup page", resp.StatusCode, loc)
	}
}
