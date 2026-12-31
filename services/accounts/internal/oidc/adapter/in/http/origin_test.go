package http_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	oidchttp "github.com/fumikun/hr/services/accounts/internal/oidc/adapter/in/http"
	"github.com/fumikun/hr/services/accounts/internal/oidc/app"
	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
)

// TestSplitOriginDiscoveryUsesIdPOrigin は、Discovery の発行者と URL が IdP の公開の origin（accounts.）だけを指すことを確かめる。
// 要求の Host が accounts. でも、hr. でも同じ文書が返る（ルーティングは Host に依らない）。
func TestSplitOriginDiscoveryUsesIdPOrigin(t *testing.T) {
	r := newRigWith(t, splitIssuer, splitSPA)
	for _, host := range []string{"accounts.example.test", "hr.example.test"} {
		req, _ := http.NewRequest("GET", r.ts.URL+"/.well-known/openid-configuration", nil)
		req.Host = host
		resp, err := r.c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("discovery via %s = %d", host, resp.StatusCode)
		}
		if doc["issuer"] != splitIssuer {
			t.Fatalf("issuer via %s = %v", host, doc["issuer"])
		}
		n := 0
		for k, v := range doc {
			s, ok := v.(string)
			if !ok || !(strings.HasSuffix(k, "_endpoint") || strings.HasSuffix(k, "_uri")) {
				continue
			}
			n++
			if !strings.HasPrefix(s, splitIssuer+"/") {
				t.Errorf("%s = %q, want the IdP origin", k, s)
			}
		}
		if n < 5 {
			t.Fatalf("only %d endpoint URLs in discovery", n)
		}
	}
}

// TestSplitOriginHandOffGoesToSPA は、ログインしていない人の認可要求が、SPA（hr.）のログインの画面へ送られることを確かめる。
// 認可の口と続きは IdP（accounts.）にあり、画面だけが SPA の origin に残る。
func TestSplitOriginHandOffGoesToSPA(t *testing.T) {
	r := newRigWith(t, splitIssuer, splitSPA)
	dual := r.f.CreateClient(app.ClientInput{ID: "vote-app", Name: "投票", Kind: domain.KindConfidential, FirstParty: true, RedirectURIs: []string{rpRedirect},
		AllowedScopes: []string{"openid", "profile", "email"}, AccessTokenTTL: 10 * time.Minute})
	r.secrets["vote-app"] = r.takeSecret(dual)

	resp := r.authorize(authQuery("vote-app", "openid profile email", challenge(verifier), "S256"))
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("authorize = %d", resp.StatusCode)
	}
	next := r.follow(resp) // 続き（ログインしていない）
	loc := next.Header.Get("Location")
	if !strings.HasPrefix(loc, splitSPA+oidchttp.PathLogin+"?") {
		t.Fatalf("hand-off Location = %q, want the SPA origin", loc)
	}
}
