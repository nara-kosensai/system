package app

import (
	"context"
	"errors"
	"log/slog"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/services/accounts/internal/config"
	fedhttp "github.com/fumikun/hr/services/accounts/internal/fedcm/adapter/in/http"
	fedapp "github.com/fumikun/hr/services/accounts/internal/fedcm/app"
	fedport "github.com/fumikun/hr/services/accounts/internal/fedcm/port"
	oidcapp "github.com/fumikun/hr/services/accounts/internal/oidc/app"
	oidcport "github.com/fumikun/hr/services/accounts/internal/oidc/port"
)

// ProvideFedCM は FedCM（SPEC-07）の業務を組み立てる。IdP の origin は cfg.IDOrigin()。
// 認可・同意・取り消しは OpenID Connect の業務（oidcSvc）を使い、ログインは oidcSessions と同じ口を使う。
func ProvideFedCM(oidcSvc *oidcapp.Service, sessions oidcport.Sessions, rec auditport.Recorder, dir oidcport.Directory,
	cfg *config.Config) *fedapp.Service {
	return &fedapp.Service{
		Provider: fedProvider{Svc: oidcSvc},
		Sessions: fedSessions{S: sessions},
		Accounts: fedAccounts{D: dir},
		Audit:    rec,
		Origin:   cfg.IDOrigin(),
	}
}

// ProvideFedCMHTTP は FedCM の入口（/.well-known/web-identity・/fedcm/*）。
func ProvideFedCMHTTP(svc *fedapp.Service, cfg *config.Config, log *slog.Logger) *fedhttp.Handler {
	return &fedhttp.Handler{Svc: svc, Origin: cfg.IDOrigin(), Log: log}
}

// fedSessions は FedCM の今のログインを、oidc の Sessions（主体の ctx）から読む。
type fedSessions struct{ S oidcport.Sessions }

func (s fedSessions) Current(ctx context.Context) (*fedport.Login, error) {
	l, err := s.S.Current(ctx)
	if err != nil || l == nil {
		return nil, err
	}
	return &fedport.Login{PersonID: l.PersonID, SessionID: l.SessionID, AAL: l.AAL, AMR: l.AMR, AuthTime: l.AuthTime}, nil
}

// fedAccounts はアカウントの表示（名前・メール・状態）を、oidc の人の表から読む（RP に出してよい分だけ）。
type fedAccounts struct{ D oidcport.Directory }

func (a fedAccounts) Account(ctx context.Context, id uuid.UUID) (fedport.Account, error) {
	p, err := a.D.Person(ctx, id)
	if errors.Is(err, oidcapp.ErrNotFound) {
		return fedport.Account{}, fedport.ErrNotFound
	}
	if err != nil {
		return fedport.Account{}, err
	}
	return fedport.Account{ID: p.ID, Name: p.DisplayName, Email: p.Email, Active: p.Active}, nil
}

// fedProvider は OpenID Connect の業務を FedCM の口の形で使う。
type fedProvider struct{ Svc *oidcapp.Service }

func fedLogin(l fedport.Login) oidcport.Login {
	return oidcport.Login{PersonID: l.PersonID, SessionID: l.SessionID, AAL: l.AAL, AMR: l.AMR, AuthTime: l.AuthTime}
}

func fedCaller(l fedport.Login) oidcport.Caller {
	return oidcport.Caller{PersonID: l.PersonID, SessionID: l.SessionID, AAL: l.AAL, AMR: l.AMR}
}

func (p fedProvider) Clients(ctx context.Context) ([]fedport.Client, error) {
	cls, err := p.Svc.Store.Clients(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]fedport.Client, 0, len(cls))
	for _, c := range cls {
		out = append(out, fedClientOf(c.ID, c.FedCMOrigins, c.RedirectURIs, c.FirstParty, c.Disabled()))
	}
	return out, nil
}

func (p fedProvider) Client(ctx context.Context, id string) (fedport.Client, error) {
	c, err := p.Svc.Store.Client(ctx, id)
	if errors.Is(err, oidcapp.ErrNotFound) {
		return fedport.Client{}, fedport.ErrNotFound
	}
	if err != nil {
		return fedport.Client{}, err
	}
	return fedClientOf(c.ID, c.FedCMOrigins, c.RedirectURIs, c.FirstParty, c.Disabled()), nil
}

func fedClientOf(id string, origins, redirects []string, first, disabled bool) fedport.Client {
	return fedport.Client{ID: id, FedCMOrigins: origins, RedirectURIs: redirects, FirstParty: first, Disabled: disabled}
}

func (p fedProvider) ConsentedClients(ctx context.Context, person uuid.UUID) ([]string, error) {
	rows, err := p.Svc.ListConsents(ctx, person)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.ClientID)
	}
	return out, nil
}

func (p fedProvider) Start(ctx context.Context, in fedport.StartInput) (uuid.UUID, []string, error) {
	id, scopes, err := p.Svc.StartAuthorization(ctx, oidcapp.StartInput{
		ClientID: in.ClientID, RedirectURI: in.RedirectURI, Scopes: in.Scopes, Nonce: in.Nonce,
		CodeChallenge: in.CodeChallenge, CodeChallengeMethod: in.CodeChallengeMethod, Pushed: in.Pushed,
	})
	if errors.Is(err, oidcapp.ErrUnavailable) {
		return uuid.Nil, nil, err
	}
	if err != nil {
		return uuid.Nil, nil, errors.Join(fedport.ErrRejected, err)
	}
	return id, scopes, nil
}

// Pushed は request_uri を一度だけ使う（PAR の要求は 60 秒・同じクライアントだけ。06-FR-03）。
func (p fedProvider) Pushed(ctx context.Context, requestURI, clientID string) (fedport.PushedRequest, error) {
	q, err := p.Svc.UsePushed(ctx, requestURI, clientID)
	if err != nil {
		return fedport.PushedRequest{}, errors.Join(fedport.ErrRejected, err)
	}
	return fedport.PushedRequest{ClientID: q.Get("client_id"), RedirectURI: q.Get("redirect_uri"), Scope: q.Get("scope"),
		Nonce: q.Get("nonce"), CodeChallenge: q.Get("code_challenge"), CodeChallengeMethod: q.Get("code_challenge_method")}, nil
}

func (p fedProvider) Decide(ctx context.Context, id uuid.UUID, l fedport.Login) (fedport.Decision, error) {
	ll := fedLogin(l)
	_, d, err := p.Svc.Decide(ctx, id, &ll)
	if err != nil {
		return 0, err
	}
	switch d {
	case oidcapp.DecisionIssue:
		return fedport.DecisionIssue, nil
	case oidcapp.DecisionConsent, oidcapp.DecisionConsentRequired:
		return fedport.DecisionConsent, nil
	default:
		return fedport.DecisionOther, nil
	}
}

func (p fedProvider) GrantConsent(ctx context.Context, l fedport.Login, clientID string, scopes []string) error {
	return p.Svc.GrantConsent(ctx, fedCaller(l), clientID, scopes)
}

func (p fedProvider) Issue(ctx context.Context, id uuid.UUID, l fedport.Login) (string, error) {
	code, _, err := p.Svc.IssueCode(ctx, id, fedLogin(l))
	return code, err
}

func (p fedProvider) Revoke(ctx context.Context, l fedport.Login, clientID string) error {
	err := p.Svc.RevokeConsent(ctx, fedCaller(l), clientID)
	if errors.Is(err, oidcapp.ErrNotFound) {
		return nil
	}
	return err
}
