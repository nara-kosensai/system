package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"golang.org/x/oauth2"

	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
	"github.com/fumikun/hr/services/accounts/internal/identity/port"
)

// ログインの手段（決定 2026-12-20）:
//   - Microsoft（学校のアカウント）は、最初のログインに使う。Microsoft の連携がある人だけが Google・GitHub を使える。
//   - Google・GitHub は、検証済みのメールがアカウントのメールと一致したときだけ自動で連携する（未検証は不可）。
//     Microsoft の連携がまだない人（有効になっていない人）は、Google・GitHub では入れない（ErrMicrosoftFirst）。
//   - 連携は設定画面からも行える。Microsoft の連携は外せない（一つしかなく、外すと最初のログインができなくなる）。

// fedState は認可の往復の間の状態（pre-session に置く。10分）。
type fedState struct {
	State    string    `json:"state"`
	Nonce    string    `json:"nonce"`
	Verifier string    `json:"verifier"`
	Purpose  string    `json:"purpose"` // login | link
	PersonID uuid.UUID `json:"person_id,omitempty"`
	ReturnTo string    `json:"return_to,omitempty"`
	// Signup は登録チケット（KOS の招待の id）。Microsoft の認可要求に付いていたときだけ入る（ログイン・新規登録に使う）
	Signup string `json:"signup,omitempty"`
}

// providerIdentity は、提供元が確かめた本人の情報（信頼してよい部分だけ）。
type providerIdentity struct {
	Provider string
	Tenant   string
	Subject  string
	// Emails は信頼してよいメール（検証済み）。Microsoft は Entra の email（ドメインの検査を通ったもの）
	Emails []string
	Name   string
	// MFA は提供元で多要素で確かめたか（Microsoft の amr に mfa）
	MFA bool
	// Domain は許可ドメインの検査（Microsoft だけ。nil なら検査しない）
	Domain func(email string) bool
	// Denied が空でなければ、提供元の検査で拒否した理由
	Denied string
}

// fedProvider は外部の ID の提供元（Microsoft・Google・GitHub）。
type fedProvider interface {
	name() string
	authURL(st fedState) string
	identity(ctx context.Context, code string, st fedState) (providerIdentity, error)
}

// ProviderResult はコールバックの結果。Login は purpose=login のときだけ。
type ProviderResult struct {
	Login    *Login
	Purpose  string
	ReturnTo string
}

// Google は Google の OIDC（OpenID Connect）。発行者・エンドポイントは試験で差し替える。
type Google struct {
	Issuer       string // https://accounts.google.com
	AuthURL      string
	TokenURL     string
	JWKSURL      string
	ClientID     string
	ClientSecret string
	RedirectURL  string

	oauth    *oauth2.Config
	verifier *oidc.IDTokenVerifier
}

// NewGoogle は Google の設定を作る（空の値は本番の既定）。鍵は初回の検証で取りに行く（起動では通信しない）。
func NewGoogle(ctx context.Context, g Google) (*Google, error) {
	if g.Issuer == "" {
		g.Issuer = "https://accounts.google.com"
	}
	if g.AuthURL == "" {
		g.AuthURL = "https://accounts.google.com/o/oauth2/v2/auth"
	}
	if g.TokenURL == "" {
		g.TokenURL = "https://oauth2.googleapis.com/token"
	}
	if g.JWKSURL == "" {
		g.JWKSURL = "https://www.googleapis.com/oauth2/v3/certs"
	}
	pc := oidc.ProviderConfig{IssuerURL: g.Issuer, AuthURL: g.AuthURL, TokenURL: g.TokenURL, JWKSURL: g.JWKSURL,
		Algorithms: []string{oidc.RS256}}
	p := pc.NewProvider(ctx)
	g.oauth = &oauth2.Config{ClientID: g.ClientID, ClientSecret: g.ClientSecret, RedirectURL: g.RedirectURL,
		Endpoint: p.Endpoint(), Scopes: []string{oidc.ScopeOpenID, "email", "profile"}}
	// 発行者は https://accounts.google.com（まれに accounts.google.com）。検査は下の identity で行う
	g.verifier = p.Verifier(&oidc.Config{ClientID: g.ClientID, SkipIssuerCheck: true})
	return &g, nil
}

func (g *Google) name() string { return "google" }

func (g *Google) authURL(st fedState) string {
	return g.oauth.AuthCodeURL(st.State, oidc.Nonce(st.Nonce), oauth2.S256ChallengeOption(st.Verifier))
}

func (g *Google) identity(ctx context.Context, code string, st fedState) (providerIdentity, error) {
	tok, err := g.oauth.Exchange(ctx, code, oauth2.VerifierOption(st.Verifier))
	if err != nil {
		return providerIdentity{}, err
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok {
		return providerIdentity{}, errors.New("google: no id_token")
	}
	idt, err := g.verifier.Verify(ctx, raw)
	if err != nil {
		return providerIdentity{}, err
	}
	if idt.Nonce != st.Nonce {
		return providerIdentity{}, errors.New("google: nonce does not match")
	}
	if iss := idt.Issuer; iss != "https://accounts.google.com" && iss != "accounts.google.com" {
		return providerIdentity{}, fmt.Errorf("google: issuer %q is not Google", iss)
	}
	var c struct {
		Sub           string `json:"sub"`
		Email         string `json:"email"`
		EmailVerified any    `json:"email_verified"` // Google は真偽値で返す（文字列の "true" も受ける）
		Name          string `json:"name"`
	}
	if err := idt.Claims(&c); err != nil {
		return providerIdentity{}, err
	}
	if c.Sub == "" {
		return providerIdentity{}, errors.New("google: sub is missing")
	}
	id := providerIdentity{Provider: "google", Subject: c.Sub, Name: c.Name}
	// 未検証のメールでは連携しない（Emails を空のままにする。signIn が email_unverified で拒む）
	if verified(c.EmailVerified) && c.Email != "" {
		id.Emails = []string{normalizeEmail(c.Email)}
	}
	return id, nil
}

func verified(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return x == "true"
	}
	return false
}

// GitHub は GitHub の OAuth アプリ（OIDC ではない）。ユーザー ID と、検証済みのメールの一覧を API で読む。
type GitHub struct {
	AuthURL      string
	TokenURL     string
	APIURL       string
	ClientID     string
	ClientSecret string
	RedirectURL  string

	oauth *oauth2.Config
}

// NewGitHub は GitHub の設定を作る（空の値は本番の既定）。
func NewGitHub(g GitHub) *GitHub {
	if g.AuthURL == "" {
		g.AuthURL = "https://github.com/login/oauth/authorize"
	}
	if g.TokenURL == "" {
		g.TokenURL = "https://github.com/login/oauth/access_token"
	}
	if g.APIURL == "" {
		g.APIURL = "https://api.github.com"
	}
	g.APIURL = strings.TrimRight(g.APIURL, "/")
	g.oauth = &oauth2.Config{ClientID: g.ClientID, ClientSecret: g.ClientSecret, RedirectURL: g.RedirectURL,
		Endpoint: oauth2.Endpoint{AuthURL: g.AuthURL, TokenURL: g.TokenURL}, Scopes: []string{"read:user", "user:email"}}
	return &g
}

func (g *GitHub) name() string { return "github" }

func (g *GitHub) authURL(st fedState) string {
	return g.oauth.AuthCodeURL(st.State, oauth2.S256ChallengeOption(st.Verifier))
}

func (g *GitHub) identity(ctx context.Context, code string, st fedState) (providerIdentity, error) {
	tok, err := g.oauth.Exchange(ctx, code, oauth2.VerifierOption(st.Verifier))
	if err != nil {
		return providerIdentity{}, err
	}
	client := g.oauth.Client(ctx, tok)
	var u struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
		Name  string `json:"name"`
	}
	if err := getGitHub(ctx, client, g.APIURL+"/user", &u); err != nil {
		return providerIdentity{}, err
	}
	var emails []struct {
		Email    string `json:"email"`
		Verified bool   `json:"verified"`
	}
	if err := getGitHub(ctx, client, g.APIURL+"/user/emails", &emails); err != nil {
		return providerIdentity{}, err
	}
	if u.ID == 0 {
		return providerIdentity{}, errors.New("github: user id is missing")
	}
	id := providerIdentity{Provider: "github", Subject: strconv.FormatInt(u.ID, 10), Name: u.Name}
	if id.Name == "" {
		id.Name = u.Login
	}
	// 検証済みのものだけ（全部）。未検証のメールでは連携しない
	for _, e := range emails {
		if e.Verified && e.Email != "" {
			id.Emails = append(id.Emails, normalizeEmail(e.Email))
		}
	}
	return id, nil
}

func getGitHub(ctx context.Context, c *http.Client, url string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("github: %s returned %d", url, res.StatusCode)
	}
	return json.NewDecoder(res.Body).Decode(dst)
}

// provider は名前の提供元を返す（設定がなければ ErrNotFound。入口は 404）。
func (s *Service) provider(name string) (fedProvider, error) {
	switch name {
	case "microsoft":
		if s.Entra != nil {
			return s.Entra, nil
		}
	case "google":
		if s.Google != nil {
			return s.Google, nil
		}
	case "github":
		if s.GitHub != nil {
			return s.GitHub, nil
		}
	}
	return nil, domain.ErrNotFound
}

// ProviderEnabled は提供元が設定されているか（ログインの画面の表示）。
func (s *Service) ProviderEnabled(name string) bool {
	_, err := s.provider(name)
	return err == nil
}

// ProviderStart は提供元の認可の URL を返す。purpose が link のときは pr が要る（連携。03-FR-23）。
// Microsoft の認可には、認可要求に付いた登録チケットを入れる（SignupOf。空なら無し）。
func (s *Service) ProviderStart(ctx context.Context, name, preTok, purpose string, pr *port.Principal, returnTo string) (string, error) {
	p, err := s.provider(name)
	if err != nil {
		return "", err
	}
	st := fedState{State: randomString(), Nonce: randomString(), Verifier: oauth2.GenerateVerifier(), Purpose: purpose, ReturnTo: safeReturnTo(returnTo)}
	switch purpose {
	case "login":
		if name == "microsoft" && s.SignupOf != nil {
			signup, err := s.SignupOf(ctx, returnTo)
			if err != nil {
				return "", err
			}
			st.Signup = signup
		}
	case "link":
		if pr == nil {
			return "", domain.ErrLoginFailed
		}
		st.PersonID = pr.PersonID
	default:
		return "", domain.ErrLoginFailed
	}
	if err := putPre(ctx, s.Store, preTok, preKey(name), st, s.Clock.Now()); err != nil {
		return "", err
	}
	return p.authURL(st), nil
}

func preKey(name string) string { return "fed:" + name }

// denialError は拒否の理由（監査の語）を、呼び出し元に返す error にする。
// 画面の案内に使うもの（microsoft_first・conflict・email_unverified）だけ別の error。ほかは ErrLoginFailed。
func denialError(reason string) error {
	switch reason {
	case "microsoft_first":
		return domain.ErrMicrosoftFirst
	case "bound_to_other", "already_linked", "identity_mismatch", "ambiguous_email":
		return domain.ErrLinkConflict
	case "email_unverified":
		return domain.ErrEmailUnverified
	}
	return domain.ErrLoginFailed
}

// ProviderCallback は提供元からの戻りを処理する。失敗の理由は監査に残し、呼び出し元には理由に応じた error を返す（denialError）。
// 失敗のときも、結果の Purpose（login か link）を返す（連携の失敗は設定の画面へ戻すため）。
func (s *Service) ProviderCallback(ctx context.Context, name, preTok, state, code string, m Meta) (*ProviderResult, error) {
	var purpose string
	res, err := s.providerCallback(ctx, name, preTok, state, code, m, &purpose)
	if err != nil {
		return &ProviderResult{Purpose: purpose}, err
	}
	return res, nil
}

func (s *Service) providerCallback(ctx context.Context, name, preTok, state, code string, m Meta, purpose *string) (*ProviderResult, error) {
	p, err := s.provider(name)
	if err != nil {
		return nil, err
	}
	var st fedState
	if err := takePre(ctx, s.Store, preTok, preKey(name), &st, s.Clock.Now()); err != nil {
		return nil, err
	}
	*purpose = st.Purpose
	if state == "" || state != st.State {
		return nil, domain.ErrLoginFailed
	}
	id, err := p.identity(ctx, code, st)
	if err != nil {
		s.Log.WarnContext(ctx, "identity: federated token", "provider", name, "err", err)
		_ = s.audit(ctx, nil, m, "identity.login", "federated", name, "denied", "token_invalid", nil)
		return nil, domain.ErrLoginFailed
	}
	if id.Denied != "" {
		_ = s.audit(ctx, nil, m, "identity.login", "federated", name, "denied", id.Denied, map[string]any{"tid": id.Tenant})
		s.Log.WarnContext(ctx, "identity: federated login denied", "provider", name, "reason", id.Denied, "tid", logSafe(id.Tenant))
		return nil, domain.ErrLoginFailed
	}
	return s.signIn(ctx, st, id, m)
}

// signIn は、確かめた本人の情報から、連携・ログイン（または連携の追加）を行う。ここが規則の本体。
func (s *Service) signIn(ctx context.Context, st fedState, id providerIdentity, m Meta) (*ProviderResult, error) {
	now := s.Clock.Now()
	res := &ProviderResult{Purpose: st.Purpose, ReturnTo: st.ReturnTo}
	fed, err := s.Store.FederatedBySubject(ctx, id.Provider, id.Tenant, id.Subject)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	deny := func(reason string) (*ProviderResult, error) {
		_ = s.audit(ctx, nil, m, "identity.login", "federated", id.Provider, "denied", reason, map[string]any{"tid": id.Tenant})
		s.Log.WarnContext(ctx, "identity: federated sign-in denied", "provider", id.Provider, "reason", reason)
		return nil, denialError(reason)
	}

	if st.Purpose == "link" {
		if id.Provider != "microsoft" && len(id.Emails) == 0 {
			// 連携の画面でも、未検証のメールでは結び付けない（Google・GitHub の検証済みのメールが要る）
			return deny("email_unverified")
		}
		if fed != nil {
			if fed.PersonID != st.PersonID {
				return deny("bound_to_other")
			}
			return res, nil // すでにこの人の連携
		}
		if cur, err := s.Store.FederatedOf(ctx, st.PersonID, id.Provider); err == nil && cur != nil {
			return deny("already_linked")
		} else if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return nil, err
		}
		if err := s.linkIdentity(ctx, st.PersonID, nil, id, now, m, "identity.federated.link"); err != nil {
			return nil, err
		}
		return res, nil
	}

	var p *domain.Person
	if fed != nil {
		if p, err = s.Store.PersonByID(ctx, fed.PersonID); err != nil {
			return nil, err
		}
		if id.Domain != nil && !id.Domain(p.Email) {
			return deny("domain_not_allowed")
		}
		if id.Provider != "microsoft" {
			if ok, err := s.hasMicrosoft(ctx, p.ID); err != nil {
				return nil, err
			} else if !ok {
				return deny("microsoft_first")
			}
		}
		if err := s.Store.TouchFederated(ctx, fed.ID, now); err != nil {
			return nil, err
		}
	} else {
		if id.Provider != "microsoft" && len(id.Emails) == 0 {
			return deny("email_unverified")
		}
		var created bool
		p, created, err = s.matchPerson(ctx, id, st, now, m, deny)
		if err != nil {
			return nil, err
		}
		if p == nil {
			return deny("unknown_person")
		}
		if created {
			// 登録チケットで作った人は、Microsoft の連携も作成のなかで済んでいる
			signup := st.Signup
			login, err := s.completeSignIn(ctx, p, id.Provider, id.MFA, signup, m)
			if err != nil {
				return nil, err
			}
			res.Login = login
			return res, nil
		}
		if id.Provider != "microsoft" {
			ok, err := s.hasMicrosoft(ctx, p.ID)
			if err != nil {
				return nil, err
			}
			if !ok {
				return deny("microsoft_first")
			}
		}
		cur, err := s.Store.FederatedOf(ctx, p.ID, id.Provider)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return nil, err
		}
		// 前のテナントの Microsoft の連携は、いまのテナントのものに置き換える（oid はテナントごとに違う）
		if cur != nil && (id.Provider != "microsoft" || cur.Tenant == id.Tenant) {
			return deny("identity_mismatch")
		}
		if err := s.linkIdentity(ctx, p.ID, cur, id, now, m, "identity.federated.auto_link"); err != nil {
			return nil, err
		}
	}

	signup := ""
	if id.Provider == "microsoft" {
		signup = st.Signup
	}
	mfa := id.MFA
	login, err := s.completeSignIn(ctx, p, id.Provider, mfa, signup, m)
	if err != nil {
		return nil, err
	}
	res.Login = login
	return res, nil
}

// matchPerson は、まだ連携のない本人の情報から人を決める。
// Microsoft は、ドメインの検査を通ったメールが一致する人（03-FR-22）。一致がなく登録チケットがあれば、人を作る。
// Google・GitHub は、検証済みのメールが一致する人だけ（未検証は使わない）。二つ以上一致すれば曖昧として拒否する。
func (s *Service) matchPerson(ctx context.Context, id providerIdentity, st fedState, now time.Time, m Meta, deny func(string) (*ProviderResult, error)) (*domain.Person, bool, error) {
	var found []*domain.Person
	seen := map[uuid.UUID]bool{}
	for _, e := range id.Emails {
		p, err := s.Store.PersonByEmail(ctx, normalizeEmail(e))
		if errors.Is(err, domain.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, false, err
		}
		if !seen[uuid.UUID(p.ID)] {
			seen[uuid.UUID(p.ID)] = true
			found = append(found, p)
		}
	}
	switch {
	case len(found) > 1:
		_, err := deny("ambiguous_email")
		return nil, false, err
	case len(found) == 1:
		return found[0], false, nil
	}
	// 一致がない: Microsoft の登録チケットがあれば、KOS が作ると保証した人として作る（決定 6）
	if id.Provider != "microsoft" || st.Signup == "" || len(id.Emails) == 0 || !validEmail(id.Emails[0]) {
		return nil, false, nil
	}
	var p *domain.Person
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		var err error
		p, err = s.Store.CreatePerson(ctx, id.Emails[0], displayNameFor(id.Name, id.Emails[0]), now)
		if err != nil {
			return err
		}
		if err := s.Store.InsertFederated(ctx, &Federated{ID: s.IDs.New(), PersonID: p.ID, Provider: id.Provider, Tenant: id.Tenant, Subject: id.Subject}); err != nil {
			return err
		}
		if err := s.publishLifecycle(ctx, uuid.UUID(p.ID), "created"); err != nil {
			return err
		}
		return s.audit(ctx, nil, m, "identity.signup", "person", uuid.UUID(p.ID).String(), "success", "", map[string]any{"invite": st.Signup, "provider": id.Provider})
	})
	if err != nil {
		return nil, false, err
	}
	return p, true, nil
}

// linkIdentity は連携を作る（Microsoft の初回は、ここでアクティベートもする。決定 3・11）。old があれば、それを外して置き換える。
func (s *Service) linkIdentity(ctx context.Context, person uuid.UUID, old *Federated, id providerIdentity, now time.Time, m Meta, action string) error {
	f := &Federated{ID: s.IDs.New(), PersonID: person, Provider: id.Provider, Tenant: id.Tenant, Subject: id.Subject}
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if old != nil {
			if err := s.Store.DeleteFederated(ctx, person, old.ID); err != nil {
				return err
			}
		}
		if err := s.Store.InsertFederated(ctx, f); err != nil {
			return err
		}
		if id.Provider == "microsoft" {
			if err := s.Store.ActivateAccount(ctx, person, now); err != nil {
				return err
			}
		}
		// 連携の変化は KOS に知らせる（学生の確認に使う。10-FR-73）
		if err := s.publishLifecycle(ctx, person, "updated"); err != nil {
			return err
		}
		return s.audit(ctx, nil, m, action, "person", person.String(), "success", "", map[string]any{"provider": id.Provider, "tid": id.Tenant})
	})
}

// hasMicrosoft は人が Microsoft の連携を持つか（最初のログインを済ませているか）。
func (s *Service) hasMicrosoft(ctx context.Context, person uuid.UUID) (bool, error) {
	f, err := s.Store.FederatedOf(ctx, person, "microsoft")
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	return f != nil, err
}

// completeSignIn はログインの最後の段。Microsoft の多要素（mfa）は aal2 のセッションにする。
func (s *Service) completeSignIn(ctx context.Context, p *domain.Person, provider string, mfa bool, signup string, m Meta) (*Login, error) {
	f := domain.Factor(provider)
	if provider == "microsoft" && mfa {
		second := domain.FactorMFA
		return s.issueSession(ctx, p, f, &second, signup, m)
	}
	return s.completeFirstWith(ctx, p, f, signup, m)
}

// UnlinkProvider は自分の連携を外す（決定 4）。Microsoft は外せない。
func (s *Service) UnlinkProvider(ctx context.Context, pr *port.Principal, name string, m Meta) error {
	if name == "microsoft" {
		return domain.ErrLastMicrosoft
	}
	if _, err := s.provider(name); err != nil {
		return err
	}
	f, err := s.Store.FederatedOf(ctx, pr.PersonID, name)
	if err != nil {
		return err
	}
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.DeleteFederated(ctx, pr.PersonID, f.ID); err != nil {
			return err
		}
		if err := s.publishLifecycle(ctx, pr.PersonID, "updated"); err != nil {
			return err
		}
		return s.audit(ctx, pr, m, "identity.federated.unlink", "person", pr.PersonID.String(), "success", "", map[string]any{"provider": name})
	})
}

// Federations は自分の連携の一覧（連携の画面）。
func (s *Service) Federations(ctx context.Context, pr *port.Principal) ([]Federated, error) {
	return s.Store.FederatedList(ctx, pr.PersonID)
}

// displayNameFor は表示名（Entra や提供元の名前。なければメールの @ より前）を100字以内にする。
func displayNameFor(name, email string) string {
	n := strings.TrimSpace(name)
	if n == "" {
		n = email
		if at := strings.IndexByte(email, '@'); at > 0 {
			n = email[:at]
		}
	}
	if utf8.RuneCountInString(n) > 100 {
		n = string([]rune(n)[:100])
	}
	return n
}
