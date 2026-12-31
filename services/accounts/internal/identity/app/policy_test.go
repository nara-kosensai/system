package app_test

import (
	"slices"
	"testing"

	"github.com/fumikun/hr/services/accounts/internal/identity/app"
	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
)

// 2つ目の確認は任意（決定 2026-12-22）。管理者も一般の人も、登録がなければ一つの要素でログインできる。
// 登録した人だけ、一つ目の要素（SSO）のあとに認証アプリかリカバリーコードを求める。パスキーのログインは単独で完了する。

// パスキーだけで aal2（UV 必須）。2つ目の確認を登録していても、パスキーのログインは待たせずに完了する。
func TestPasskeyAloneCompletes(t *testing.T) {
	e := newEnv(t)
	e.user(t, "member@example.test", false, true)
	dev := e.dev(t, "member@example.test")
	a := e.register(t, dev.Principal)
	e.svc.SecondFactor = &fakeSecond{enrolled: true, totp: "654321"}

	l, err := e.passkeyLogin(t, a)
	if err != nil {
		t.Fatal(err)
	}
	if l.Pending || l.Principal == nil || l.Principal.AAL != "aal2" {
		t.Fatalf("passkey login: pending %v aal %v, want a complete aal2 session", l.Pending, l.Principal)
	}
}

// 開発用ログインは本番では使えない。一つの要素（aal1）のまま。
func TestDevLoginIsOneFactor(t *testing.T) {
	e := newEnv(t)
	e.user(t, "member@example.test", false, true)
	l := e.dev(t, "member@example.test")
	if l.Principal.AAL != "aal1" {
		t.Fatalf("dev login: aal %s, want aal1", l.Principal.AAL)
	}
}

// Microsoft（Entra）: amr に mfa があれば、Entra が多要素で確かめたので aal2。認証アプリを登録していても求めない。
func TestMicrosoftWithMFAClaimIsAAL2(t *testing.T) {
	e, f := microsoftEnv(t)
	e.user(t, "taro@st.example.test", true, true)
	e.svc.SecondFactor = &fakeSecond{enrolled: true, totp: "654321"}

	res, err := f.login(t, e, map[string]any{"oid": "oid-taro", "sub": "s", "email": "taro@st.example.test", "amr": []string{"pwd", "mfa"}}, "login", nil)
	if err != nil {
		t.Fatal(err)
	}
	p := res.Login.Principal
	if res.Login.Pending || p == nil || p.AAL != "aal2" {
		t.Fatalf("microsoft mfa: pending %v aal %v, want a complete aal2 session", res.Login.Pending, p)
	}
	if !slices.Contains(p.AMR, "mfa") || !slices.Contains(p.AMR, "microsoft") {
		t.Fatalf("microsoft mfa: amr %v, want mfa and microsoft", p.AMR)
	}
}

// amr がなく、認証アプリも登録していない管理者・一般の人は、一つの要素（aal1）でログインできる（待たせない）。
func TestMicrosoftWithoutMFAAndWithoutFactorIsOneFactor(t *testing.T) {
	for _, admin := range []bool{true, false} {
		e, f := microsoftEnv(t)
		e.user(t, "taro@st.example.test", admin, true)

		res, err := f.login(t, e, map[string]any{"oid": "oid-taro", "sub": "s", "email": "taro@st.example.test"}, "login", nil)
		if err != nil {
			t.Fatal(err)
		}
		p := res.Login.Principal
		if res.Login.Pending || p == nil || p.AAL != "aal1" {
			t.Fatalf("admin=%v: pending %v principal %+v, want a complete aal1 session", admin, res.Login.Pending, p)
		}
		if slices.Contains(p.AMR, "mfa") {
			t.Fatalf("admin=%v: amr %v must not contain mfa", admin, p.AMR)
		}
	}
}

// Microsoft の一つ目のあとで、認証アプリを登録した人は2つ目を待つ。mfa があるときは待たずに aal2（既存の判定）。
func TestMicrosoftSecondFactorFollowsAMR(t *testing.T) {
	e, f := microsoftEnv(t)
	e.user(t, "taro@st.example.test", true, true)
	e.svc.SecondFactor = &fakeSecond{enrolled: true, totp: "654321"}

	res, err := f.login(t, e, map[string]any{"oid": "oid-taro", "sub": "s", "email": "taro@st.example.test"}, "login", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Login == nil || !res.Login.Pending || res.Login.Principal != nil {
		t.Fatalf("microsoft without mfa and with TOTP should wait for the second factor: %+v", res.Login)
	}

	res, err = f.login(t, e, map[string]any{"oid": "oid-taro", "sub": "s", "email": "taro@st.example.test", "amr": []string{"mfa"}}, "login", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Login == nil || res.Login.Pending || res.Login.Principal == nil || res.Login.Principal.AAL != "aal2" {
		t.Fatalf("microsoft with mfa should be aal2 without a second factor: %+v", res.Login)
	}
}

// 一般の人が認証アプリを登録していれば、Google のログイン（一つ目）のあとに認証アプリを求める。
func TestMemberWithTOTPIsAskedAfterGoogle(t *testing.T) {
	e, entra := microsoftEnv(t)
	g := newFakeGoogle(t)
	e.svc.Google = g.service(t)
	e.user(t, "hanako@st.example.test", false, true)
	// 最初のログインは Microsoft（2つ目はまだ登録していない）
	if _, err := entra.login(t, e, map[string]any{"oid": "oid-hanako", "email": "hanako@st.example.test", "name": "花子"}, "login", nil); err != nil {
		t.Fatal(err)
	}
	e.svc.SecondFactor = &fakeSecond{enrolled: true, totp: "654321"}

	res, err := g.login(t, e, map[string]any{"email": "hanako@st.example.test"}, "login", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Login == nil || !res.Login.Pending || res.Login.Principal != nil {
		t.Fatalf("google with TOTP enrolled should wait for the second factor: %+v", res.Login)
	}
	l, err := e.svc.FinishSecondFactor(e.ctx, res.Login.Token, domain.FactorTOTP, "654321", e.m)
	if err != nil {
		t.Fatal(err)
	}
	if l.Pending || l.Principal == nil || l.Principal.AAL != "aal2" || !slices.Equal(l.Principal.AMR, []string{"google", "totp"}) {
		t.Fatalf("after the second factor: %+v", l.Principal)
	}
}

// 認証アプリを登録していない一般の人は、Google のログインだけで完了する（aal1）。
func TestMemberWithoutTOTPGetsOneFactorFromGoogle(t *testing.T) {
	e, entra := microsoftEnv(t)
	g := newFakeGoogle(t)
	e.svc.Google = g.service(t)
	e.user(t, "hanako@st.example.test", false, true)
	if _, err := entra.login(t, e, map[string]any{"oid": "oid-hanako", "email": "hanako@st.example.test", "name": "花子"}, "login", nil); err != nil {
		t.Fatal(err)
	}
	e.svc.SecondFactor = &fakeSecond{enrolled: false}

	res, err := g.login(t, e, map[string]any{"email": "hanako@st.example.test"}, "login", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Login.Pending || res.Login.Principal == nil || res.Login.Principal.AAL != "aal1" {
		t.Fatalf("google without TOTP: pending %v principal %+v, want a complete aal1 session", res.Login.Pending, res.Login.Principal)
	}
}

// microsoftEnv は Entra（偽の OIDC サーバー）をつないだ環境を作る。
func microsoftEnv(t *testing.T) (*env, *fakeEntra) {
	t.Helper()
	e := newEnv(t)
	f := newFakeEntra(t)
	en, err := app.NewEntra(e.ctx, app.Entra{Authority: f.srv.URL, ClientID: "client", ClientSecret: "s", RedirectURL: "https://hr.example/cb",
		AllowedTenants: []string{f.tid}, AllowedDomains: []string{"*.example.test"}})
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Entra = en
	return e, f
}
