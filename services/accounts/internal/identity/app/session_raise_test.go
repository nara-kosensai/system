package app_test

import (
	"testing"

	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
)

// 登録（認証アプリ・パスキー）の後、今のログインは2つ目の要素を持つ aal2 になり、トークンは作り直される（03-FR-52）。
func TestRaiseSessionMakesLoginAAL2AndRotatesToken(t *testing.T) {
	e := newEnv(t)
	e.user(t, "admin@example.test", true, true)
	l := e.dev(t, "admin@example.test")
	if l.Principal.AAL != "aal1" {
		t.Fatalf("dev login: aal %s, want aal1", l.Principal.AAL)
	}

	// 登録のない人のログインからは、要素を足せない（pre-session や主体なし）
	if _, err := e.svc.RaiseSession(e.ctx, nil, domain.FactorTOTP, e.m); err == nil {
		t.Fatal("RaiseSession without a principal must fail")
	}
	if _, err := e.svc.RaiseSession(e.ctx, l.Principal, domain.Factor("email_otp"), e.m); err == nil {
		t.Fatal("RaiseSession must accept only passkey or totp")
	}

	// パスキーを登録する（この登録のあと、今のログインを aal2 に上げられる）
	e.register(t, l.Principal)

	tok, err := e.svc.RaiseSession(e.ctx, l.Principal, domain.FactorPasskey, e.m)
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := e.svc.Resolve(e.ctx, l.Token); p != nil {
		t.Fatal("old token still valid after raising the session")
	}
	np, _ := e.svc.Resolve(e.ctx, tok)
	if np == nil || np.SessionID != l.Principal.SessionID {
		t.Fatal("new token does not resolve to the same session")
	}
	if np.AAL != "aal2" {
		t.Fatalf("after raise: aal %s, want aal2", np.AAL)
	}
}
