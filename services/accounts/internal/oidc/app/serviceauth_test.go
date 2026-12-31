package app_test

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/fumikun/hr/services/accounts/internal/oidc/app"
	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
	"github.com/fumikun/hr/services/accounts/internal/oidc/oidctest"
)

// serviceClient はサービスどうしの呼び出しのクライアント（private_key_jwt の機密・service=true）を登録する。
func serviceClient(t *testing.T, f *oidctest.Fixture, id string, key *ecdsa.PrivateKey, scopes []string) {
	t.Helper()
	raw, _ := json.Marshal(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "ES256", Use: "sig"}}})
	in := thirdParty(id, rpRedirect)
	in.Kind = domain.KindConfidential
	in.AuthMethod, in.JWKS = domain.AuthMethodJWT, raw
	in.AllowedScopes = scopes
	in.Service = true
	f.CreateClient(in)
}

// TestServiceTokenIssueAndVerify は client_credentials の発行と、内部 API の検査（署名・aud・期限・スコープ・有効なクライアント）を確かめる。
func TestServiceTokenIssueAndVerify(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	serviceClient(t, f, "svc-hr", newES256(t), []string{domain.ScopeBuddycomSync})
	cl, err := f.Svc.GetClient(ctx, "svc-hr")
	if err != nil {
		t.Fatal(err)
	}

	tok, ttl, err := f.Svc.IssueServiceToken(ctx, cl, []string{domain.ScopeBuddycomSync})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if ttl != cl.AccessTokenTTL {
		t.Fatalf("ttl = %v", ttl)
	}
	sp, err := f.Svc.VerifyServiceToken(ctx, tok)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if sp.ClientID != "svc-hr" || len(sp.Scopes) != 1 || sp.Scopes[0] != domain.ScopeBuddycomSync {
		t.Fatalf("principal = %+v", sp)
	}

	// 登録にないスコープは発行しない（サービスの範囲を登録に限る）
	if _, _, err := f.Svc.IssueServiceToken(ctx, cl, []string{domain.ScopeBuddycomRead}); err == nil {
		t.Fatal("issued a scope that is not registered")
	}
	// 人の要求の scope は、サービスの token では使えない
	if _, _, err := f.Svc.IssueServiceToken(ctx, cl, []string{"openid"}); err == nil {
		t.Fatal("issued a non-service scope")
	}

	// 人の（RP の）アクセストークンは aud がクライアントなので、内部 API では使えない
	refreshClient(t, f, "rp-other")
	_, access, _ := issueWithScopes(t, f, "rp-other", "openid")
	if _, err := f.Svc.VerifyServiceToken(ctx, access); err == nil {
		t.Fatal("an access token for another audience was accepted")
	}

	// 期限切れ
	f.Clock.Advance(ttl + time.Minute)
	if _, err := f.Svc.VerifyServiceToken(ctx, tok); err == nil {
		t.Fatal("expired token accepted")
	}
}

// TestServiceClientMustBeActive は止めたクライアント・service でないクライアントを拒む。
func TestServiceClientMustBeActive(t *testing.T) {
	f := oidctest.New(t, false)
	ctx := context.Background()
	serviceClient(t, f, "svc-hr", newES256(t), []string{domain.ScopeBuddycomSync})
	cl, err := f.Svc.GetClient(ctx, "svc-hr")
	if err != nil {
		t.Fatal(err)
	}
	tok, _, err := f.Svc.IssueServiceToken(ctx, cl, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Svc.VerifyServiceToken(ctx, tok); err != nil {
		t.Fatalf("before disable: %v", err)
	}
	if _, err := f.Pool.Exec(ctx, `UPDATE oidc_client SET disabled_at = now() WHERE id = 'svc-hr'`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Svc.VerifyServiceToken(ctx, tok); err == nil {
		t.Fatal("token of a disabled service client accepted")
	}

	refreshClient(t, f, "rp-plain")
	plain, err := f.Svc.GetClient(ctx, "rp-plain")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.Svc.IssueServiceToken(ctx, plain, nil); err == nil {
		t.Fatal("issued a service token for a client that is not a service")
	}
}

var _ = app.ErrNotFound
