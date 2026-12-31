package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// Entra は Microsoft Entra ID での OIDC ログイン（03-FR-20〜24）。最初のログインの手段（決定 2026-12-20）。
type Entra struct {
	// Authority は https://login.microsoftonline.com（試験では偽の OIDC サーバー）
	Authority      string
	ClientID       string
	ClientSecret   string
	RedirectURL    string
	AllowedTenants []string
	AllowedDomains []string

	oauth    *oauth2.Config
	verifier *oidc.IDTokenVerifier
}

// NewEntra は設定から Entra を作る。発行者はテナントごとに変わるため、発行者の検査は手で行う。
func NewEntra(ctx context.Context, e Entra) (*Entra, error) {
	if e.Authority == "" {
		e.Authority = "https://login.microsoftonline.com"
	}
	e.Authority = strings.TrimRight(e.Authority, "/")
	// 検査を素通りさせないため、テナントとドメインの許可がなければ作らない（起動を止める）
	if len(e.AllowedTenants) == 0 || len(e.AllowedDomains) == 0 {
		return nil, errors.New("ALLOWED_TENANT_IDS and ALLOWED_EMAIL_DOMAINS are required when AUTH_MICROSOFT_ENTRA_ID_ID is set")
	}
	path := "organizations"
	if len(e.AllowedTenants) == 1 {
		path = e.AllowedTenants[0]
	}
	pc := oidc.ProviderConfig{
		IssuerURL:  e.Authority + "/{tenantid}/v2.0",
		AuthURL:    e.Authority + "/" + path + "/oauth2/v2.0/authorize",
		TokenURL:   e.Authority + "/" + path + "/oauth2/v2.0/token",
		JWKSURL:    e.Authority + "/common/discovery/v2.0/keys",
		Algorithms: []string{oidc.RS256},
	}
	p := pc.NewProvider(ctx)
	e.oauth = &oauth2.Config{
		ClientID: e.ClientID, ClientSecret: e.ClientSecret, RedirectURL: e.RedirectURL,
		Endpoint: p.Endpoint(), Scopes: []string{oidc.ScopeOpenID, "email", "profile"},
	}
	e.verifier = p.Verifier(&oidc.Config{ClientID: e.ClientID, SkipIssuerCheck: true})
	return &e, nil
}

// name は提供元の名前（連携の値・監査）。
func (e *Entra) name() string { return "microsoft" }

// authURL は認可の URL を返す（state・nonce・PKCE を入れる）。
func (e *Entra) authURL(st fedState) string {
	return e.oauth.AuthCodeURL(st.State, oidc.Nonce(st.Nonce), oauth2.S256ChallengeOption(st.Verifier),
		oauth2.SetAuthURLParam("prompt", "select_account"))
}

type entraClaims struct {
	Iss               string `json:"iss"`
	Tid               string `json:"tid"`
	Oid               string `json:"oid"`
	Email             string `json:"email"`
	PreferredUsername string `json:"preferred_username"`
	Name              string `json:"name"`
	// Amr は認証の方法（RFC 8176）。"mfa" があれば Entra が多要素で確かめた。なければ一つの要素（03-FR-20）
	Amr []string `json:"amr"`
}

// identity はコードを交換し、ID トークンを検査して、提供元の本人の情報を返す。
// 検査の理由（テナント・発行者・ドメイン）は Denied に入れる（03-FR-21）。nOAuth（email の書き換え）の対策として、
// 検証済みの署名のある ID トークンの email だけを使い、許可ドメインを必ず確かめる。
func (e *Entra) identity(ctx context.Context, code string, st fedState) (providerIdentity, error) {
	c, err := e.claims(ctx, code, st)
	if err != nil {
		return providerIdentity{}, err
	}
	id := providerIdentity{
		Provider: "microsoft", Tenant: c.Tid, Subject: c.Oid, Name: c.Name,
		MFA: slices.Contains(c.Amr, "mfa"), Domain: e.domainOK,
	}
	if reason := e.check(c); reason != "" {
		id.Denied = reason
		return id, nil
	}
	id.Emails = []string{normalizeEmail(c.Email)}
	return id, nil
}

func (e *Entra) claims(ctx context.Context, code string, st fedState) (entraClaims, error) {
	var c entraClaims
	tok, err := e.oauth.Exchange(ctx, code, oauth2.VerifierOption(st.Verifier))
	if err != nil {
		return c, err
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok {
		return c, errors.New("no id_token")
	}
	idt, err := e.verifier.Verify(ctx, raw)
	if err != nil {
		return c, err
	}
	if err := idt.Claims(&c); err != nil {
		return c, err
	}
	if idt.Nonce != st.Nonce {
		return c, errors.New("nonce does not match")
	}
	return c, nil
}

// check はテナント・発行者・メールのドメインを検査し、拒否の理由を返す（03-FR-21）。
func (e *Entra) check(c entraClaims) string {
	if c.Tid == "" {
		return "tid_missing"
	}
	if c.Iss != fmt.Sprintf("%s/%s/v2.0", e.Authority, c.Tid) {
		return "issuer_mismatch"
	}
	if !containsString(e.AllowedTenants, c.Tid) {
		return "tenant_not_allowed"
	}
	if c.Oid == "" {
		return "subject_missing"
	}
	if c.Email == "" || !e.domainOK(c.Email) {
		return "domain_not_allowed"
	}
	return ""
}

func (e *Entra) domainOK(email string) bool {
	at := strings.LastIndexByte(email, '@')
	return at > 0 && isDomainAllowed(strings.ToLower(email[at+1:]), e.AllowedDomains)
}
