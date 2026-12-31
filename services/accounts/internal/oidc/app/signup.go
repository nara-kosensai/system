package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
	"github.com/fumikun/hr/services/accounts/internal/oidc/port"
)

// 登録チケット（signup ticket。決定 2026-12-20・KOS の招待）。
//
// KOS（first-party の機密クライアント）が、認証つきの PAR の要求に signup_ticket として付ける JWT。
//   - 署名: KOS の登録の JWKS の鍵（KOS のサービスの鍵）。ES256 など clientAssertionAlgs
//   - iss = KOS のクライアント ID（= 認証したクライアント）、sub = 同じ値
//   - aud = Kosensai ID の発行者（ACCOUNTS_ISSUER）か "accounts-signup"
//   - exp は今から15分以内。jti は一度だけ使える（signup_ticket_use）
//   - invite: KOS の招待リンクの id（文字列）。Microsoft で一致する人がいなければ、この招待で人を作る
//
// 検査に通ったチケットの invite は、その認可要求（oidc_auth_request）に付き、Microsoft のログインに渡る。
// 検査は PAR の時点で行う（ブラウザの遷移の要求では、チケットを受けない）。

const (
	// SignupTicketParam は PAR の要求のパラメータ名
	SignupTicketParam = "signup_ticket"
	// SignupTicketAudience は登録チケットの aud の一つ（発行者の値も使える）
	SignupTicketAudience = "accounts-signup"
	// SignupClaim は ID トークンのクレーム（登録チケットでログインした。値は招待の id）
	SignupClaim = "kosensai_signup"

	// SignupPushedParam は、検査に通ったチケットの招待の id を、押し付けた要求の中に残す名前。
	// クライアントが送っても使わない（PAR の入口で削り、検査の後にだけ入れる）
	SignupPushedParam = "kosensai_signup_invite"
	// signupTicketMaxLifetime は exp の上限（今から15分）
	signupTicketMaxLifetime = 15 * time.Minute
)

// ErrSignupTicket は登録チケットが使えないとき（署名・発行者・宛先・期限・使用済み・クライアント）。
var ErrSignupTicket = errors.New("oidc: signup ticket is invalid")

type signupCtxKey struct{}

// WithSignupInvite は、検査に通った登録チケットの招待を、認可要求の作成に渡す ctx を作る。
func WithSignupInvite(ctx context.Context, invite string) context.Context {
	return context.WithValue(ctx, signupCtxKey{}, invite)
}

// signupInviteFrom は ctx の登録チケットの招待（なければ空）。
func signupInviteFrom(ctx context.Context) string {
	v, _ := ctx.Value(signupCtxKey{}).(string)
	return v
}

// CheckSignupTicket は登録チケットを検査し、一度だけ使う（jti を記録する）。招待の id を返す。
// cl は認証に通ったクライアント（機密・first_party・private_key_jwt のみ）。audiences は aud に使ってよい値。
// 結果（使った・拒んだ理由）は監査に残す。拒んだときは ErrSignupTicket を返す。
func (s *Service) CheckSignupTicket(ctx context.Context, cl domain.Client, ticket string, audiences []string) (string, error) {
	invite, reason, err := s.verifySignupTicket(ctx, cl, ticket, audiences)
	if err != nil {
		return "", err
	}
	if reason != "" {
		s.signupRecord(ctx, cl.ID, "denied", reason, "")
		return "", ErrSignupTicket
	}
	s.signupRecord(ctx, cl.ID, "success", "", invite)
	return invite, nil
}

// verifySignupTicket は検査の本体。拒む理由（監査の語）を reason に返す。err は記録の失敗（DB）だけ。
func (s *Service) verifySignupTicket(ctx context.Context, cl domain.Client, ticket string, audiences []string) (invite, reason string, err error) {
	if cl.Kind != domain.KindConfidential || !cl.FirstParty || cl.AuthMethod != domain.AuthMethodJWT {
		return "", "client_not_allowed", nil
	}
	obj, perr := jose.ParseSigned(ticket, clientAssertionAlgs)
	if perr != nil || len(obj.Signatures) != 1 {
		return "", "malformed", nil
	}
	key, ok := jwksKey(cl.JWKS, obj.Signatures[0].Header)
	if !ok {
		return "", "unknown_key", nil
	}
	payload, perr := obj.Verify(key)
	if perr != nil {
		return "", "bad_signature", nil
	}
	var c struct {
		jwt.Claims
		Invite string `json:"invite"`
	}
	if json.Unmarshal(payload, &c) != nil {
		return "", "malformed", nil
	}
	if c.Issuer != cl.ID || c.Subject != cl.ID {
		return "", "issuer_mismatch", nil
	}
	if !slices.ContainsFunc(audiences, func(a string) bool { return slices.Contains(c.Audience, a) }) {
		return "", "wrong_audience", nil
	}
	now := s.now()
	if c.Expiry == nil || c.ID == "" || c.Invite == "" || len(c.Invite) > 200 {
		return "", "malformed", nil
	}
	exp := c.Expiry.Time()
	if !now.Before(exp) {
		return "", "expired", nil
	}
	if exp.After(now.Add(signupTicketMaxLifetime)) {
		return "", "lifetime_too_long", nil
	}
	fresh, err := s.Store.UseSignupTicketJTI(ctx, c.ID, c.Invite, cl.ID, exp, now)
	if err != nil {
		return "", "", err
	}
	if !fresh {
		return "", "replayed", nil
	}
	return c.Invite, "", nil
}

// SignupInviteOf は、認可の続き（returnTo = ContinuePath?id=…）に付いた登録チケットの招待を返す。
// 続きでなければ、保留でなければ、空を返す（エラーにしない。Microsoft の認可の開始で使う）。
func (s *Service) SignupInviteOf(ctx context.Context, returnTo string) (string, error) {
	u, err := url.Parse(returnTo)
	if err != nil || u.Path != ContinuePath || u.Scheme != "" || u.Host != "" {
		return "", nil // 続きは、この origin の相対の経路だけ
	}
	id, err := uuid.Parse(u.Query().Get("id"))
	if err != nil {
		return "", nil
	}
	row, err := s.Store.AuthRequest(ctx, id)
	if IsNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if row.AnsweredAt != nil || !s.now().Before(row.ExpiresAt) {
		return "", nil
	}
	return row.SignupInvite, nil
}

// signupRecord は登録チケットの監査（検査の結果）。記録の失敗は、検査の結果を変えない（ログに残す側の仕事）。
func (s *Service) signupRecord(ctx context.Context, clientID, result, reason, invite string) {
	_ = s.record(ctx, port.Caller{}, actSignupTicket, result, reason, "oidc_client", clientID, map[string]any{"invite": invite})
}
