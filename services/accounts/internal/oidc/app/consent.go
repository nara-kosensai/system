package app

import (
	"context"
	"net/url"
	"slices"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
	"github.com/fumikun/hr/services/accounts/internal/oidc/port"
)

// promptConsent は prompt=consent（毎回同意の画面を出す。06-FR-07）。
const promptConsent = "consent"

// needsConsent は、この要求に同意の画面が要るかを返す（06-FR-30）。
// 公式アプリ（first_party）も、ほかのアプリと同じに扱う（画面に公式の印を出す）。
// prompt=consent は、この要求でまだ答えていなければ出す。
// それ以外は、同意がないか、要求のスコープが同意より増えていれば出す。
func (s *Service) needsConsent(ctx context.Context, row AuthRequestRow, cl domain.Client, person uuid.UUID) (bool, error) {
	if slices.Contains(row.Params.Prompt, promptConsent) && row.ConsentAt == nil {
		return true, nil
	}
	c, err := s.Store.Consent(ctx, person, cl.ID)
	if IsNotFound(err) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return !domain.ConsentCovers(c.Scopes, row.Params.Scopes), nil
}

// PendingConsent は、同意の画面に出す内容（クライアントの名前・ロゴ・スコープ）。
type PendingConsent struct {
	RequestID uuid.UUID
	Client    domain.Client
	Scopes    []string
}

// PendingConsentFor は、この人の認可要求が同意を待っているときの内容を返す。待っていなければ ErrConflict。
func (s *Service) PendingConsentFor(ctx context.Context, id uuid.UUID, login *port.Login) (PendingConsent, error) {
	row, dec, err := s.Decide(ctx, id, login)
	if err != nil {
		return PendingConsent{}, err
	}
	if dec != DecisionConsent && dec != DecisionConsentRequired {
		return PendingConsent{}, ErrConflict
	}
	cl, err := s.Store.Client(ctx, row.ClientID)
	if err != nil {
		return PendingConsent{}, err
	}
	return PendingConsent{RequestID: id, Client: cl, Scopes: row.Params.Scopes}, nil
}

// AnswerConsent は同意の画面の答えを記録する（06-FR-30・31）。許すなら同意を保存し、拒むならこの要求を答えたことにして、コードは出さない。
func (s *Service) AnswerConsent(ctx context.Context, id uuid.UUID, login *port.Login, allow bool) (AuthRequestRow, error) {
	row, dec, err := s.Decide(ctx, id, login)
	if err != nil {
		return AuthRequestRow{}, err
	}
	if dec != DecisionConsent && dec != DecisionConsentRequired {
		return AuthRequestRow{}, ErrConflict
	}
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		now := s.now()
		c := port.Caller{PersonID: login.PersonID, SessionID: login.SessionID, AAL: login.AAL, AMR: login.AMR}
		if !allow {
			// 拒んだ要求は答えたことにする（後からコードを出せないように）
			person, sess, at := login.PersonID, login.SessionID, login.AuthTime
			row.PersonID, row.SessionID, row.AuthTime = &person, &sess, &at
			row.AnsweredAt = &now
			ok, err := s.Store.AnswerAuthRequest(ctx, row, now)
			if err != nil {
				return err
			}
			if !ok {
				return ErrConflict
			}
			return s.record(ctx, c, actConsentDeny, "denied", "user denied", "oidc_auth_request", id.String(),
				map[string]any{"client": row.ClientID})
		}
		if err := s.Store.UpsertConsent(ctx, ConsentRow{PersonID: login.PersonID, ClientID: row.ClientID,
			Scopes: row.Params.Scopes, GrantedAt: now}); err != nil {
			return err
		}
		if err := s.Store.MarkAuthRequestConsent(ctx, id, now); err != nil {
			return err
		}
		return s.record(ctx, c, actConsentGrant, "success", "", "oidc_consent", row.ClientID,
			map[string]any{"scopes": row.Params.Scopes})
	})
	return row, err
}

// GrantConsent は同意を保存する（FedCM の disclosure_text_shown。07-FR-07）。06-FR-30 の同意の画面と同じ記録を残す。
func (s *Service) GrantConsent(ctx context.Context, c port.Caller, clientID string, scopes []string) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		now := s.now()
		if err := s.Store.UpsertConsent(ctx, ConsentRow{PersonID: c.PersonID, ClientID: clientID, Scopes: scopes, GrantedAt: now}); err != nil {
			return err
		}
		return s.record(ctx, c, actConsentGrant, "success", "", "oidc_consent", clientID,
			map[string]any{"scopes": scopes, "via": "fedcm"})
	})
}

// ListConsents は、人が連携しているアプリの一覧（06-FR-31）。
func (s *Service) ListConsents(ctx context.Context, person uuid.UUID) ([]ConsentRow, error) {
	return s.Store.Consents(ctx, person)
}

// RevokeConsent は同意を取り消し、そのクライアントのリフレッシュトークンとアクセストークンを失効させる（06-FR-31）。
func (s *Service) RevokeConsent(ctx context.Context, c port.Caller, clientID string) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		ok, err := s.Store.DeleteConsent(ctx, c.PersonID, clientID)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		refresh, access, err := s.Store.RevokeForPersonClient(ctx, c.PersonID, clientID, s.now())
		if err != nil {
			return err
		}
		return s.record(ctx, c, actConsentRevoke, "success", "", "oidc_consent", clientID,
			map[string]any{"revoked_refresh_tokens": refresh, "revoked_access_tokens": access})
	})
}

// FinishConsent は同意の画面の答えを記録し、そのあとの認可の結果の URL を返す（SPA の同意の口。06-FR-30・05）。
// 許せば認可コードの URL、拒めば access_denied の URL（state と iss を付ける）。
func (s *Service) FinishConsent(ctx context.Context, id uuid.UUID, login *port.Login, allow bool) (string, error) {
	row, err := s.AnswerConsent(ctx, id, login, allow)
	if err != nil {
		return "", err
	}
	if !allow {
		return s.RedirectURL(row, "", "access_denied", "the user denied the request"), nil
	}
	// 同意のあとは、ふつうの続きと同じ判定（ログインの状態は変わらないので、コードが出る）
	_, dec, err := s.Decide(ctx, id, login)
	if err != nil {
		return "", err
	}
	if dec != DecisionIssue {
		return "", ErrConflict
	}
	code, row, err := s.IssueCode(ctx, id, *login)
	if err != nil {
		return "", err
	}
	return s.RedirectURL(row, code, "", ""), nil
}

// RedirectURL は認可の結果を、登録の redirect_uri に付けた URL（code か error。state と iss を付ける。06-FR-05）。
func (s *Service) RedirectURL(row AuthRequestRow, code, errType, desc string) string {
	u, err := url.Parse(row.Params.RedirectURI)
	if err != nil {
		return row.Params.RedirectURI
	}
	q := u.Query()
	if code != "" {
		q.Set("code", code)
	} else {
		q.Set("error", errType)
		if desc != "" {
			q.Set("error_description", desc)
		}
	}
	if row.Params.State != "" {
		q.Set("state", row.Params.State)
	}
	q.Set("iss", s.Origin)
	u.RawQuery = q.Encode()
	return u.String()
}
