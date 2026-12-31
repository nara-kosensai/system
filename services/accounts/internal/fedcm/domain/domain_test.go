package domain

import (
	"errors"
	"reflect"
	"testing"
)

func TestParseParamsRequiresS256AndRedirect(t *testing.T) {
	ok := `{"code_challenge":"abc","code_challenge_method":"S256","redirect_uri":"https://rp.example.test/cb","scope":"openid"}`
	if _, err := ParseParams(ok); err != nil {
		t.Fatalf("valid params: %v", err)
	}
	for name, raw := range map[string]string{
		"empty":        "",
		"not json":     "{",
		"no challenge": `{"code_challenge_method":"S256","redirect_uri":"https://rp.example.test/cb"}`,
		"plain method": `{"code_challenge":"abc","code_challenge_method":"plain","redirect_uri":"https://rp.example.test/cb"}`,
		"no method":    `{"code_challenge":"abc","redirect_uri":"https://rp.example.test/cb"}`,
		"no redirect":  `{"code_challenge":"abc","code_challenge_method":"S256"}`,
	} {
		if _, err := ParseParams(raw); !errors.Is(err, ErrInvalidRequest) {
			t.Errorf("%s: err = %v, want ErrInvalidRequest", name, err)
		}
	}
}

func TestScopesDefaultAndBasic(t *testing.T) {
	if got := Scopes(""); !reflect.DeepEqual(got, DefaultScopes) {
		t.Fatalf("default scopes = %v", got)
	}
	if got := Scopes("openid  email"); !reflect.DeepEqual(got, []string{"openid", "email"}) {
		t.Fatalf("scopes = %v", got)
	}
	if !BasicOnly([]string{"openid", "profile", "email"}) || BasicOnly([]string{"openid", "offline_access"}) || BasicOnly(nil) {
		t.Fatal("BasicOnly")
	}
}

func TestOriginAllowedIsExact(t *testing.T) {
	allowed := []string{"https://rp.example.test", "http://localhost:3000"}
	for origin, want := range map[string]bool{
		"https://rp.example.test":     true,
		"https://rp.example.test/":    false,
		"https://RP.example.test":     false,
		"https://rp.example.test:443": false,
		"http://localhost:3000":       true,
		"https://evil.example.test":   false,
		"null":                        false,
		"":                            false,
	} {
		if got := OriginAllowed(origin, allowed); got != want {
			t.Errorf("OriginAllowed(%q) = %v, want %v", origin, got, want)
		}
	}
}
