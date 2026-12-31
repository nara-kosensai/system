package domain

import (
	"errors"
	"testing"
	"time"
)

func validInput() ClientInput {
	return ClientInput{ID: "vote-app", Name: "投票", Kind: KindPublic, RedirectURIs: []string{"https://vote.example.test/cb"},
		AllowedScopes: []string{ScopeOpenID, ScopeProfile}, AccessTokenTTL: 10 * time.Minute}
}

func TestValidateInputRedirectRules(t *testing.T) {
	if err := ValidateInput(validInput()); err != nil {
		t.Fatalf("valid input: %v", err)
	}
	cases := map[string]string{
		"wildcard":  "https://*.example.test/cb",
		"http-host": "http://vote.example.test/cb",
		"fragment":  "https://vote.example.test/cb#x",
		"custom":    "myapp://cb",
		"no-host":   "https:///cb",
	}
	for name, uri := range cases {
		in := validInput()
		in.RedirectURIs = []string{uri}
		if err := ValidateInput(in); !errors.Is(err, ErrInvalidClient) {
			t.Errorf("%s (%s): err = %v, want ErrInvalidClient", name, uri, err)
		}
	}
	// 開発用の localhost の http は許す（06-FR-04）
	in := validInput()
	in.RedirectURIs = []string{"http://localhost:5173/cb"}
	if err := ValidateInput(in); err != nil {
		t.Errorf("localhost http: %v", err)
	}
}

func TestValidateInputScopesAndTTL(t *testing.T) {
	in := validInput()
	in.AllowedScopes = []string{ScopeProfile}
	if err := ValidateInput(in); !errors.Is(err, ErrInvalidClient) {
		t.Errorf("scopes without openid: %v", err)
	}
	in = validInput()
	in.AllowedScopes = []string{ScopeOpenID, "kosensai:unknown"}
	if err := ValidateInput(in); !errors.Is(err, ErrInvalidClient) {
		t.Errorf("unsupported scope: %v", err)
	}
	in = validInput()
	in.AccessTokenTTL = 11 * time.Minute
	if err := ValidateInput(in); !errors.Is(err, ErrInvalidClient) {
		t.Errorf("ttl above 10 minutes: %v", err)
	}
}

// 登録にないスコープは黙って落とす。openid は登録がなくても要求できる（06-FR-20）。
func TestFilterScopesDropsUnregistered(t *testing.T) {
	c := Client{AllowedScopes: []string{ScopeProfile, ScopeEmail}}
	got := FilterScopes(c, []string{"openid", "profile", "email", "kosensai:roles", "profile", "student_number"})
	want := []string{"openid", "profile", "email"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestIsLocalhost(t *testing.T) {
	for host, want := range map[string]bool{"localhost:3000": true, "127.0.0.1": true, "[::1]:8080": true, "example.test": false, "localhost.example.test": false} {
		if got := IsLocalhost(host); got != want {
			t.Errorf("IsLocalhost(%q) = %v", host, got)
		}
	}
}
