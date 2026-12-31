package domain

import (
	"errors"
	"testing"
)

// 同意は、要求のスコープを全部含むときだけ足りる（06-FR-30）。
func TestConsentCovers(t *testing.T) {
	if !ConsentCovers([]string{"openid", "profile"}, []string{"openid"}) {
		t.Fatal("subset not covered")
	}
	if ConsentCovers([]string{"openid"}, []string{"openid", "email"}) {
		t.Fatal("scope growth covered by old consent")
	}
}

// 認証方式: 公開は none。機密は指定がなければ client_secret_basic。
func TestResolveAuthMethod(t *testing.T) {
	cases := map[[2]string]string{
		{KindPublic, ""}:                  AuthMethodNone,
		{KindPublic, AuthMethodJWT}:       AuthMethodNone,
		{KindConfidential, ""}:            AuthMethodBasic,
		{KindConfidential, AuthMethodJWT}: AuthMethodJWT,
	}
	for in, want := range cases {
		if got := ResolveAuthMethod(in[0], in[1]); got != want {
			t.Errorf("ResolveAuthMethod(%s,%q) = %s, want %s", in[0], in[1], got, want)
		}
	}
}

// 内部のアプリでなければ、登録の subject_type が public でも仮名にする（06-FR-11）。
func TestPublicSubjectNeedsFirstParty(t *testing.T) {
	if !(Client{FirstParty: true, SubjectType: SubjectPublic}).PublicSubject() {
		t.Fatal("first-party public subject refused")
	}
	if (Client{FirstParty: false, SubjectType: SubjectPublic}).PublicSubject() {
		t.Fatal("third-party got the person id as subject")
	}
	if (Client{FirstParty: true, SubjectType: SubjectPairwise}).PublicSubject() {
		t.Fatal("pairwise client got the person id as subject")
	}
}

// リソース（RFC 8707）は絶対の https の URI だけ（フラグメントは不可）。private_key_jwt は JWKS が要る。
func TestValidateInputResourcesAndAuthMethod(t *testing.T) {
	in := validInput()
	in.AllowedResources = []string{"https://api.example.test"}
	if err := ValidateInput(in); err != nil {
		t.Fatalf("valid resource: %v", err)
	}
	in.AllowedResources = []string{"https://api.example.test/#frag"}
	if err := ValidateInput(in); !errors.Is(err, ErrInvalidClient) {
		t.Fatalf("resource with fragment accepted: %v", err)
	}
	conf := validInput()
	conf.Kind = KindConfidential
	conf.AuthMethod = AuthMethodJWT
	if err := ValidateInput(conf); !errors.Is(err, ErrInvalidClient) {
		t.Fatalf("private_key_jwt without jwks accepted: %v", err)
	}
	conf.JWKS = []byte(`{"keys":[]}`)
	if err := ValidateInput(conf); err != nil {
		t.Fatalf("private_key_jwt with jwks: %v", err)
	}
	pub := validInput()
	pub.AuthMethod = AuthMethodJWT
	pub.JWKS = []byte(`{"keys":[]}`)
	if err := ValidateInput(pub); !errors.Is(err, ErrInvalidClient) {
		t.Fatalf("public client with private_key_jwt accepted: %v", err)
	}
	conf.AuthMethod = "none"
	if err := ValidateInput(conf); !errors.Is(err, ErrInvalidClient) {
		t.Fatalf("unknown method for a confidential client accepted: %v", err)
	}
}
