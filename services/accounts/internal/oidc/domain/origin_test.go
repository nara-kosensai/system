package domain

import "testing"

func TestFedCMOriginValidation(t *testing.T) {
	base := func(origins ...string) ClientInput {
		return ClientInput{ID: "rp-demo", Name: "デモ", Kind: KindPublic, RedirectURIs: []string{"https://rp.example.test/cb"},
			AllowedScopes: []string{"openid"}, AccessTokenTTL: 5 * 60 * 1e9, FedCMOrigins: origins}
	}
	for _, ok := range [][]string{nil, {"https://rp.example.test"}, {"https://rp.example.test:8443"}, {"http://localhost:3000"}} {
		if err := ValidateInput(base(ok...)); err != nil {
			t.Errorf("origins %v: %v", ok, err)
		}
	}
	for _, bad := range []string{"https://rp.example.test/", "https://rp.example.test/path", "http://rp.example.test",
		"https://user@rp.example.test", "rp.example.test", "https://rp.example.test?x=1", "https://RP.example.test"} {
		if err := ValidateInput(base(bad)); err == nil {
			t.Errorf("origin %q was accepted", bad)
		}
	}
}
