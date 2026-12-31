package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/fumikun/hr/services/accounts/internal/oidc/app"
	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
	"github.com/fumikun/hr/services/accounts/internal/oidc/oidctest"
)

// 2つ目の確認は任意（決定 2026-12-22）。登録のない人は、aal1 のログインで認可コードが出る（管理者も一般の人も）。
func TestSecondFactorIsOptional(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	f.CreateClient(app.ClientInput{ID: "policy-app", Name: "試験", Kind: domain.KindConfidential, FirstParty: true,
		RedirectURIs: []string{rpRedirect}, AllowedScopes: []string{domain.ScopeOpenID}, AccessTokenTTL: 10 * time.Minute})
	for _, who := range []string{"admin", "member"} {
		person := f.Admin
		if who == "member" {
			person = f.Member
		}
		row := authRequest(t, f.Svc, "policy-app", []string{"openid"})
		l := f.Login(person)
		if l.AAL != "aal1" {
			t.Fatalf("%s: login aal %s, want aal1", who, l.AAL)
		}
		if _, err := f.Svc.AnswerConsent(ctx, row.ID, l, true); err != nil {
			t.Fatalf("%s: consent: %v", who, err)
		}
		if _, dec, err := f.Svc.Decide(ctx, row.ID, l); err != nil || dec != app.DecisionIssue {
			t.Fatalf("%s at aal1: decision %v err %v, want issue", who, dec, err)
		}
		if _, _, err := f.Svc.IssueCode(ctx, row.ID, *l); err != nil {
			t.Fatalf("%s: IssueCode at aal1: %v", who, err)
		}
	}
}
