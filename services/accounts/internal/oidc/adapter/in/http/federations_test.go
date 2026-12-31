package http_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/oidc/app"
	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
)

// TestFederationsClaimOnlyForRequestedScope は、連携している外部のアカウントの提供元の名前（kosensai:federations）が、
// そのスコープを要求したときの ID トークンにだけ入り、ID（subject）は入らないことを確かめる（10-FR-73）。
func TestFederationsClaimOnlyForRequestedScope(t *testing.T) {
	r := newRig(t)
	dual := r.f.CreateClient(app.ClientInput{ID: "hr-rp", Name: "KOS（試験）", Kind: domain.KindConfidential, FirstParty: true,
		RedirectURIs: []string{rpRedirect}, AllowedScopes: []string{"openid", domain.ScopeFederations}, AccessTokenTTL: 10 * time.Minute})
	secret := r.takeSecret(dual)
	r.secrets["hr-rp"] = secret
	if _, err := r.f.Pool.Exec(context.Background(), `INSERT INTO federated_identity (id, person_id, provider, tenant, subject)
		VALUES ($1, $2, 'microsoft', 'tid-1', 'oid-secret-1')`, uuid.New(), r.f.Member); err != nil {
		t.Fatal(err)
	}
	r.f.LoginAAL2(r.f.Member)

	exchange := func(scope string) map[string]any {
		t.Helper()
		resp := r.authorize(authQuery("hr-rp", scope, challenge(verifier), "S256"))
		if resp.StatusCode != http.StatusFound {
			t.Fatalf("authorize(%q) = %d", scope, resp.StatusCode)
		}
		code, _, _ := codeOf(t, r.followAgreed(resp))
		status, body := r.token("hr-rp", secret, url.Values{"grant_type": {"authorization_code"}, "code": {code},
			"redirect_uri": {rpRedirect}, "code_verifier": {verifier}})
		if status != http.StatusOK {
			t.Fatalf("token(%q) = %d %v", scope, status, body)
		}
		_, claims := jwtParts(t, body["id_token"].(string))
		return claims
	}

	with := exchange("openid " + domain.ScopeFederations)
	fed, ok := with[domain.ScopeFederations].([]any)
	if !ok || len(fed) != 1 || fed[0] != "microsoft" {
		t.Fatalf("kosensai:federations = %v, want [microsoft]", with[domain.ScopeFederations])
	}
	for k, v := range with {
		if s, _ := v.(string); s == "oid-secret-1" {
			t.Fatalf("外部の ID が claim %q に出ている", k)
		}
	}
	without := exchange("openid")
	if _, ok := without[domain.ScopeFederations]; ok {
		t.Fatalf("scope を要求しないのに kosensai:federations が出ている: %v", without[domain.ScopeFederations])
	}
}
