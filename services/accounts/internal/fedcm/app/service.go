// Package app は FedCM（SPEC-07）の業務: 結果のアカウント一覧・認可コードの発行・同意の取り消し。
package app

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/services/accounts/internal/fedcm/domain"
	"github.com/fumikun/hr/services/accounts/internal/fedcm/port"
)

// 監査の操作名（07-FR-11 の記録）
const (
	ActAssertion  = "fedcm.assertion"
	ActDisconnect = "fedcm.disconnect"
	resourceKind  = "oidc_client"
)

// Service は FedCM の業務。IdP の origin（発行者）は Origin。
type Service struct {
	Provider port.Provider
	Sessions port.Sessions
	Accounts port.Accounts
	Audit    port.Audit
	Origin   string
	Now      func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Account は accounts エンドポイントの一件。
type Account struct {
	ID              uuid.UUID
	Name            string
	Email           string
	ApprovedClients []string
}

// login は今のログインと、その人のアカウント（有効なもの）を返す。未ログインは ErrUnauthenticated、停止中は ErrForbidden。
func (s *Service) login(ctx context.Context) (port.Login, port.Account, error) {
	l, err := s.Sessions.Current(ctx)
	if err != nil {
		return port.Login{}, port.Account{}, err
	}
	if l == nil {
		return port.Login{}, port.Account{}, domain.ErrUnauthenticated
	}
	a, err := s.Accounts.Account(ctx, l.PersonID)
	if errors.Is(err, port.ErrNotFound) {
		return port.Login{}, port.Account{}, domain.ErrUnauthenticated
	}
	if err != nil {
		return port.Login{}, port.Account{}, err
	}
	if !a.Active {
		return port.Login{}, port.Account{}, domain.ErrForbidden
	}
	return *l, a, nil
}

// AllowedOrigin は Origin が、どれかの有効なクライアントの許可オリジンか（CORS の応答を付けるかの判定）。
func (s *Service) AllowedOrigin(ctx context.Context, origin string) (bool, error) {
	cls, err := s.Provider.Clients(ctx)
	if err != nil {
		return false, err
	}
	for _, c := range cls {
		if !c.Disabled && domain.OriginAllowed(origin, c.FedCMOrigins) {
			return true, nil
		}
	}
	return false, nil
}

// ListAccounts は、ログイン中の人のアカウントと、FedCM で使えるクライアントの一覧（approved_clients。07-FR-03・04）を返す。
// approved_clients は、本人が同意したクライアントで、FedCM の許可オリジンを持つもの（公式アプリも同じ）。
func (s *Service) ListAccounts(ctx context.Context) ([]Account, error) {
	l, a, err := s.login(ctx)
	if err != nil {
		return nil, err
	}
	cls, err := s.Provider.Clients(ctx)
	if err != nil {
		return nil, err
	}
	consented, err := s.Provider.ConsentedClients(ctx, l.PersonID)
	if err != nil {
		return nil, err
	}
	approved := []string{}
	for _, c := range cls {
		if c.Disabled || len(c.FedCMOrigins) == 0 {
			continue
		}
		if slices.Contains(consented, c.ID) {
			approved = append(approved, c.ID)
		}
	}
	return []Account{{ID: a.ID, Name: a.Name, Email: a.Email, ApprovedClients: approved}}, nil
}

// client は、クライアントが FedCM で使えるか（登録があり、止まっておらず、Origin が許可オリジンに一致する）を確かめる。
func (s *Service) client(ctx context.Context, id, origin string) (port.Client, error) {
	c, err := s.Provider.Client(ctx, id)
	if errors.Is(err, port.ErrNotFound) {
		return port.Client{}, domain.ErrForbidden
	}
	if err != nil {
		return port.Client{}, err
	}
	if c.Disabled || !domain.OriginAllowed(origin, c.FedCMOrigins) {
		return port.Client{}, domain.ErrForbidden
	}
	return c, nil
}

// AssertionInput は id_assertion の要求の中身（フォームの値）。
type AssertionInput struct {
	Origin              string
	AccountID           string
	ClientID            string
	Nonce               string
	DisclosureTextShown bool
	Params              string
}

// AssertionResult は id_assertion の応答。Token（認可コード）か、ContinueOn（同意の画面）のどちらか。
type AssertionResult struct {
	Token      string
	ContinueOn string
}

// Assertion は id_assertion を処理する（07-FR-05〜07）。
func (s *Service) Assertion(ctx context.Context, in AssertionInput) (AssertionResult, error) {
	l, a, err := s.login(ctx)
	if err != nil {
		return AssertionResult{}, err
	}
	actor := l.PersonID
	if in.AccountID != a.ID.String() {
		return AssertionResult{}, s.deny(ctx, actor, ActAssertion, in.ClientID, domain.ErrUnauthenticated, "account is not the signed-in account")
	}
	c, err := s.client(ctx, in.ClientID, in.Origin)
	if err != nil {
		return AssertionResult{}, s.deny(ctx, actor, ActAssertion, in.ClientID, err, "origin or client is not allowed")
	}
	p, err := domain.ParseParams(in.Params)
	if err != nil {
		return AssertionResult{}, s.deny(ctx, actor, ActAssertion, in.ClientID, err, "params need request_uri, or a S256 code_challenge and redirect_uri")
	}
	nonce := in.Nonce
	pushed := p.RequestURI != ""
	if pushed {
		// PAR で送った要求（PKCE・戻り先・スコープ・nonce は PAR の中身。PAR の nonce と一致しなければ断る）
		pr, err := s.Provider.Pushed(ctx, p.RequestURI, c.ID)
		if err != nil {
			return AssertionResult{}, s.deny(ctx, actor, ActAssertion, in.ClientID, domain.ErrInvalidRequest, "pushed request is not usable")
		}
		if in.Nonce == "" || in.Nonce != pr.Nonce {
			return AssertionResult{}, s.deny(ctx, actor, ActAssertion, in.ClientID, domain.ErrInvalidRequest, "nonce does not match the pushed request")
		}
		nonce = pr.Nonce
		p = domain.Params{RedirectURI: pr.RedirectURI, Scope: pr.Scope, CodeChallenge: pr.CodeChallenge, CodeChallengeMethod: pr.CodeChallengeMethod}
	}
	scopes := domain.Scopes(p.Scope)
	id, scopes, err := s.Provider.Start(ctx, port.StartInput{
		ClientID: c.ID, RedirectURI: p.RedirectURI, Scopes: scopes, Nonce: nonce,
		CodeChallenge: p.CodeChallenge, CodeChallengeMethod: p.CodeChallengeMethod, Pushed: pushed,
	})
	if err != nil {
		return AssertionResult{}, s.deny(ctx, actor, ActAssertion, in.ClientID, domain.ErrInvalidRequest, "authorization request rejected")
	}
	dec, err := s.Provider.Decide(ctx, id, l)
	if err != nil {
		return AssertionResult{}, err
	}
	if dec == port.DecisionConsent {
		if c.FirstParty || !in.DisclosureTextShown || !domain.BasicOnly(scopes) {
			// 広いスコープ・開示なしは、IdP の同意の画面に送る（07-FR-07）。
			// 公式アプリは、ブラウザの開示の文では公式の印を出せないので、いつも同意の画面に送る
			if err := s.audit(ctx, actor, ActAssertion, in.ClientID, "pending", "consent screen required", map[string]any{"scopes": scopes}); err != nil {
				return AssertionResult{}, err
			}
			return AssertionResult{ContinueOn: s.Origin + "/consent?fedcm=1&id=" + id.String()}, nil
		}
		if err := s.Provider.GrantConsent(ctx, l, c.ID, scopes); err != nil {
			return AssertionResult{}, err
		}
		if dec, err = s.Provider.Decide(ctx, id, l); err != nil {
			return AssertionResult{}, err
		}
	}
	if dec != port.DecisionIssue {
		return AssertionResult{}, s.deny(ctx, actor, ActAssertion, in.ClientID, domain.ErrUnauthenticated, "sign in again")
	}
	code, err := s.Provider.Issue(ctx, id, l)
	if err != nil {
		return AssertionResult{}, err
	}
	if err := s.audit(ctx, actor, ActAssertion, in.ClientID, "success", "", map[string]any{"scopes": scopes}); err != nil {
		return AssertionResult{}, err
	}
	return AssertionResult{Token: code}, nil
}

// Disconnect は、本人のクライアントへの同意を取り消す（07-FR-08・06-FR-31）。返すのは account_id。
// 同意がなくても成功にする（取り消しは何度してもよい）。
func (s *Service) Disconnect(ctx context.Context, origin, accountID, clientID string) (string, error) {
	l, a, err := s.login(ctx)
	if err != nil {
		return "", err
	}
	actor := l.PersonID
	if accountID != a.ID.String() {
		return "", s.deny(ctx, actor, ActDisconnect, clientID, domain.ErrForbidden, "account is not the signed-in account")
	}
	if _, err := s.client(ctx, clientID, origin); err != nil {
		return "", s.deny(ctx, actor, ActDisconnect, clientID, err, "origin or client is not allowed")
	}
	if err := s.Provider.Revoke(ctx, l, clientID); err != nil {
		return "", err
	}
	if err := s.audit(ctx, actor, ActDisconnect, clientID, "success", "", nil); err != nil {
		return "", err
	}
	return a.ID.String(), nil
}

// deny は拒んだ要求を記録し、理由の error を返す。記録に失敗したら、その error を返す。
func (s *Service) deny(ctx context.Context, actor uuid.UUID, action, client string, reason error, detail string) error {
	if err := s.audit(ctx, actor, action, client, "denied", detail, nil); err != nil {
		return err
	}
	return reason
}

func (s *Service) audit(ctx context.Context, actor uuid.UUID, action, client, result, reason string, changes map[string]any) error {
	return s.Audit.Record(ctx, auditport.Event{ActorPersonID: actor, Action: action, ResourceKind: resourceKind,
		ResourceID: client, Result: result, Reason: reason, Changes: changes})
}
