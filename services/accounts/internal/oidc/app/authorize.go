package app

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
	"github.com/fumikun/hr/services/accounts/internal/oidc/port"
)

// 認可要求の prompt と acr の値（06-FR-07）
const (
	promptNone  = "none"
	promptLogin = "login"
	acrAAL2     = "aal2"
	acrAAL1     = "aal1"
)

// CheckAuthorize は認可要求を確かめる（06-FR-01・02・04・20）。要求のスコープは登録で絞り、authReq.Scopes を書き換える。
// PAR の必須（06-FR-03）は CheckPushed で確かめる（PAR で来たかどうかは HTTP の口が知っている）。
// redirect_uri が登録と一致しないときは、エラーを redirect_uri に返さない（ErrInvalidRequestRedirectURI）。
func (s *Service) CheckAuthorize(ctx context.Context, authReq *oidc.AuthRequest) error {
	cl, err := s.Store.Client(ctx, authReq.ClientID)
	if err != nil || cl.Disabled() {
		return oidc.ErrInvalidRequestRedirectURI().WithDescription("unknown or disabled client")
	}
	if !slices.Contains(cl.RedirectURIs, authReq.RedirectURI) {
		return oidc.ErrInvalidRequestRedirectURI().WithDescription("redirect_uri is not registered for this client")
	}
	if authReq.ResponseType != oidc.ResponseTypeCode {
		return &oidc.Error{ErrorType: "unsupported_response_type", Description: "only response_type=code is supported"}
	}
	if authReq.CodeChallenge == "" || authReq.CodeChallengeMethod != oidc.CodeChallengeMethodS256 {
		return oidc.ErrInvalidRequest().WithDescription("PKCE with code_challenge_method=S256 is required")
	}
	if authReq.RequestParam != "" {
		return oidc.ErrRequestNotSupported()
	}
	for _, p := range authReq.Prompt {
		switch p {
		case promptNone, promptLogin, "consent", "select_account":
		default:
			return oidc.ErrInvalidRequest().WithDescription("unsupported prompt %s", p)
		}
	}
	if slices.Contains(authReq.Prompt, promptNone) && len(authReq.Prompt) > 1 {
		return oidc.ErrInvalidRequest().WithDescription("prompt=none must be used alone")
	}
	scopes := domain.FilterScopes(cl, authReq.Scopes)
	if !slices.Contains(scopes, domain.ScopeOpenID) {
		return oidc.ErrInvalidScope().WithDescription("the scope must include openid")
	}
	authReq.Scopes = scopes
	return nil
}

// AuthParamsOf は確かめた認可要求の中身を保存の形にする。
func AuthParamsOf(r *oidc.AuthRequest) AuthParams {
	p := AuthParams{RedirectURI: r.RedirectURI, State: r.State, Nonce: r.Nonce, CodeChallenge: r.CodeChallenge,
		CodeChallengeMethod: string(r.CodeChallengeMethod), Scopes: r.Scopes, Prompt: r.Prompt, ACRValues: r.ACRValues,
		LoginHint: r.LoginHint}
	if r.MaxAge != nil {
		// max_age は秒。大きすぎる値は1年に丸める（int64 への変換のあふれも防ぐ）
		m := int64(min(*r.MaxAge, uint(365*24*3600)))
		p.MaxAge = &m
	}
	return p
}

// CreateAuthRequest は確かめた認可要求を保留の行にする（10分）。
func (s *Service) CreateAuthRequest(ctx context.Context, authReq *oidc.AuthRequest) (AuthRequestRow, error) {
	now := s.now()
	row := AuthRequestRow{ID: newID(), ClientID: authReq.ClientID, Params: AuthParamsOf(authReq), CreatedAt: now,
		ExpiresAt: now.Add(authRequestTTL), SignupInvite: signupInviteFrom(ctx)}
	if err := s.Store.InsertAuthRequest(ctx, row); err != nil {
		return AuthRequestRow{}, err
	}
	return row, nil
}

// Decision は保留の認可要求で、ログインの後に次に行うこと。
type Decision int

const (
	DecisionIssue               Decision = iota + 1 // 認可コードを出す
	DecisionLogin                                   // ログインが要る（SPA のログインへ）
	DecisionReauth                                  // 新しくログインし直す（prompt=login・max_age）
	DecisionStepUp                                  // 2要素目が要る（acr_values=aal2）
	DecisionLoginRequired                           // prompt=none でログインがない（login_required）
	DecisionInteractionRequired                     // prompt=none で再認証・2要素が要る（interaction_required）
	DecisionConsent                                 // 同意の画面が要る（SPA の同意へ。06-FR-30）
	DecisionConsentRequired                         // prompt=none で同意が要る（consent_required）
)

// Decide は保留の要求と今のログインから、次に行うことを決める（06-FR-07）。純粋な判定に近い（読むだけ）。
func (s *Service) Decide(ctx context.Context, id uuid.UUID, login *port.Login) (AuthRequestRow, Decision, error) {
	row, err := s.Store.AuthRequest(ctx, id)
	if err != nil {
		return AuthRequestRow{}, 0, err
	}
	now := s.now()
	if row.AnsweredAt != nil || !now.Before(row.ExpiresAt) {
		return row, 0, ErrNotFound
	}
	d := decide(row, login, now)
	if d == DecisionIssue && login != nil {
		cl, err := s.Store.Client(ctx, row.ClientID)
		if err != nil {
			return row, 0, err
		}
		need, err := s.needsConsent(ctx, row, cl, login.PersonID)
		if err != nil {
			return row, 0, err
		}
		if need {
			d = DecisionConsent
			if slices.Contains(row.Params.Prompt, promptNone) {
				d = DecisionConsentRequired
			}
		}
	}
	return row, d, nil
}

func decide(row AuthRequestRow, login *port.Login, now time.Time) Decision {
	none := slices.Contains(row.Params.Prompt, promptNone)
	if login == nil {
		if none {
			return DecisionLoginRequired
		}
		return DecisionLogin
	}
	reauth := slices.Contains(row.Params.Prompt, promptLogin) && login.AuthTime.Before(row.CreatedAt)
	if row.Params.MaxAge != nil && now.Sub(login.AuthTime) > time.Duration(*row.Params.MaxAge)*time.Second {
		reauth = true
	}
	if reauth {
		if none {
			return DecisionInteractionRequired
		}
		return DecisionReauth
	}
	if slices.Contains(row.Params.ACRValues, acrAAL2) && login.AAL != acrAAL2 {
		if none {
			return DecisionInteractionRequired
		}
		return DecisionStepUp
	}
	return DecisionIssue
}

// IssueCode は認可要求に答え、32バイトの認可コードを出す（06-FR-06）。1回限り・60秒。答えは一度だけ。
// 返すコードは一度だけ、リダイレクトに載せる。保存するのはその SHA-256。
func (s *Service) IssueCode(ctx context.Context, id uuid.UUID, login port.Login) (string, AuthRequestRow, error) {
	var (
		code string
		row  AuthRequestRow
	)
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		var err error
		row, err = s.Store.AuthRequest(ctx, id)
		if err != nil {
			return err
		}
		now := s.now()
		if row.AnsweredAt != nil {
			return ErrConflict
		}
		if !now.Before(row.ExpiresAt) {
			return ErrNotFound
		}
		p, err := s.Directory.Person(ctx, login.PersonID)
		if err != nil {
			return err
		}
		if !p.Active {
			return ErrNotAllowed
		}
		acr := acrAAL1
		if login.AAL == acrAAL2 {
			acr = acrAAL2
		}
		sid := login.SessionID
		person := login.PersonID
		at := login.AuthTime
		row.PersonID, row.SessionID, row.AuthTime, row.ACR, row.AMR = &person, &sid, &at, acr, login.AMR
		// 登録チケットの招待は、このログインがその招待で行われたときだけ残す（ID トークンの kosensai_signup）
		if login.SignupInvite == "" || login.SignupInvite != row.SignupInvite {
			row.SignupInvite = ""
		}
		row.AnsweredAt = &now
		ok, err := s.Store.AnswerAuthRequest(ctx, row, now)
		if err != nil {
			return err
		}
		if !ok {
			return ErrConflict
		}
		raw, err := randomBytes(32)
		if err != nil {
			return err
		}
		if err := s.Store.InsertCode(ctx, codeHash(raw), id, now, now.Add(codeTTL)); err != nil {
			return err
		}
		code = b64(raw)
		return s.record(ctx, port.Caller{PersonID: login.PersonID, SessionID: login.SessionID, AAL: login.AAL, AMR: login.AMR},
			actCodeIssue, "success", "", "oidc_auth_request", id.String(), map[string]any{"client": row.ClientID})
	})
	return code, row, err
}
