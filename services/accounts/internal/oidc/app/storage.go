package app

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/google/uuid"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
	"github.com/fumikun/hr/services/accounts/internal/oidc/port"
)

// Storage は zitadel/oidc の op.Storage を、この module の業務で満たす（SPEC-06 §5）。
// トークンの交換（認可コード・リフレッシュ・クライアント認証）は handler が自分で行う（06-FR-08・13）。
// ここの未対応のものは、ライブラリが呼ぶときだけ使う。取り消し・セッションの終了などは phase 3（06-FR-15・40・41）。
type Storage struct{ S *Service }

var _ op.Storage = (*Storage)(nil)

// authView は保留・発行の認可要求を、ライブラリの形にする（AuthRequest・TokenRequest・IDTokenRequest）。
type authView struct{ row AuthRequestRow }

func (a *authView) GetID() string         { return a.row.ID.String() }
func (a *authView) GetACR() string        { return a.row.ACR }
func (a *authView) GetAMR() []string      { return a.row.AMR }
func (a *authView) GetAudience() []string { return []string{a.row.ClientID} }
func (a *authView) GetAuthTime() time.Time {
	if a.row.AuthTime == nil {
		return time.Time{}
	}
	return *a.row.AuthTime
}
func (a *authView) GetClientID() string { return a.row.ClientID }
func (a *authView) GetCodeChallenge() *oidc.CodeChallenge {
	return &oidc.CodeChallenge{Challenge: a.row.Params.CodeChallenge, Method: oidc.CodeChallengeMethod(a.row.Params.CodeChallengeMethod)}
}
func (a *authView) GetNonce() string       { return a.row.Params.Nonce }
func (a *authView) GetRedirectURI() string { return a.row.Params.RedirectURI }
func (a *authView) GetResponseType() oidc.ResponseType {
	return oidc.ResponseTypeCode
}
func (a *authView) GetResponseMode() oidc.ResponseMode { return "" }
func (a *authView) GetScopes() []string                { return a.row.Params.Scopes }
func (a *authView) GetState() string                   { return a.row.Params.State }
func (a *authView) GetSubject() string {
	if a.row.PersonID == nil {
		return ""
	}
	return a.row.PersonID.String()
}
func (a *authView) Done() bool { return a.row.PersonID != nil }

// clientView は登録のクライアントを、ライブラリの Client の形にする。
type clientView struct{ c domain.Client }

var _ op.Client = clientView{}

// ClientView は登録のクライアントを、ライブラリの Client の形で返す（ID トークンを作るとき）。
func ClientView(c domain.Client) op.Client { return clientView{c: c} }

func (c clientView) GetID() string                    { return c.c.ID }
func (c clientView) RedirectURIs() []string           { return c.c.RedirectURIs }
func (c clientView) PostLogoutRedirectURIs() []string { return c.c.PostLogoutRedirectURIs }
func (c clientView) ApplicationType() op.ApplicationType {
	return op.ApplicationTypeWeb
}
func (c clientView) AuthMethod() oidc.AuthMethod {
	switch c.c.AuthMethod {
	case domain.AuthMethodBasic:
		return oidc.AuthMethodBasic
	case domain.AuthMethodJWT:
		return oidc.AuthMethodPrivateKeyJWT
	}
	return oidc.AuthMethodNone
}
func (c clientView) ResponseTypes() []oidc.ResponseType {
	return []oidc.ResponseType{oidc.ResponseTypeCode}
}
func (c clientView) GrantTypes() []oidc.GrantType {
	return []oidc.GrantType{oidc.GrantTypeCode, oidc.GrantTypeRefreshToken}
}

// ContinuePath は認可要求の続き。セッションは identity が /api/ の要求でしか読まないので、/api/v1 の下に置く（この経路は Go が処理する）。
const ContinuePath = "/api/v1/oauth2/continue"

// LoginURL は認可要求の続き（ContinuePath）への相対の URL。
func (c clientView) LoginURL(id string) string { return ContinuePath + "?id=" + id }
func (c clientView) AccessTokenType() op.AccessTokenType {
	return op.AccessTokenTypeJWT
}
func (c clientView) IDTokenLifetime() time.Duration { return IDTokenLifetime }
func (c clientView) DevMode() bool                  { return false }
func (c clientView) RestrictAdditionalIdTokenScopes() func(scopes []string) []string {
	return func(s []string) []string { return s }
}
func (c clientView) RestrictAdditionalAccessTokenScopes() func(scopes []string) []string {
	return func(s []string) []string { return s }
}
func (c clientView) IsScopeAllowed(scope string) bool { return c.c.AllowsScope(scope) }

// IDTokenUserinfoClaimsAssertion は真（要求したクレームは ID トークンにも入れる。06-FR-10）。
func (c clientView) IDTokenUserinfoClaimsAssertion() bool { return true }
func (c clientView) ClockSkew() time.Duration             { return 0 }

// GetClientByClientID は登録のクライアントを返す（止めているものは拒否する）。
func (st *Storage) GetClientByClientID(ctx context.Context, clientID string) (op.Client, error) {
	c, err := st.S.Store.Client(ctx, clientID)
	if err != nil {
		return nil, err
	}
	if c.Disabled() {
		return nil, oidc.ErrInvalidClient().WithDescription("client is disabled")
	}
	return clientView{c: c}, nil
}

// AuthorizeClientIDSecret は client_secret_basic の確かめ（Argon2id。06-FR-08・52）。トークンの口は AuthenticateClient を使う。
func (st *Storage) AuthorizeClientIDSecret(ctx context.Context, clientID, clientSecret string) error {
	_, err := st.S.AuthenticateClient(ctx, ClientCredentials{HasBasic: true, BasicID: clientID, BasicSecret: clientSecret}, nil)
	return err
}

// CreateAuthRequest は認可要求を保留の行にする（ライブラリの Authorize から呼ぶ）。
func (st *Storage) CreateAuthRequest(ctx context.Context, authReq *oidc.AuthRequest, _ string) (op.AuthRequest, error) {
	row, err := st.S.CreateAuthRequest(ctx, authReq)
	if err != nil {
		return nil, err
	}
	return &authView{row: row}, nil
}

// AuthRequestByID は保留の要求を読む。
func (st *Storage) AuthRequestByID(ctx context.Context, id string) (op.AuthRequest, error) {
	u, err := uuid.Parse(id)
	if err != nil {
		return nil, oidc.ErrInvalidRequest()
	}
	row, err := st.S.Store.AuthRequest(ctx, u)
	if err != nil {
		return nil, err
	}
	return &authView{row: row}, nil
}

// AuthRequestByCode は認可コードを使う（1回限り。06-FR-06）。2回目は、そのコードから出したトークンをすべて失効させる。
func (st *Storage) AuthRequestByCode(ctx context.Context, code string) (op.AuthRequest, error) {
	raw, err := base64.RawURLEncoding.DecodeString(code)
	if err != nil {
		return nil, oidc.ErrInvalidGrant().WithDescription("unknown code")
	}
	now := st.S.now()
	use, err := st.S.Store.UseCode(ctx, codeHash(raw), now)
	if err != nil {
		return nil, err
	}
	if !use.Found {
		return nil, oidc.ErrInvalidGrant().WithDescription("unknown code")
	}
	if use.Used {
		// 再利用: 最初のコードから出したアクセストークンと、リフレッシュトークンの系列を失効させる（06-FR-06）。失効は記録する
		n, err := st.S.Store.RevokeTokensForRequest(ctx, use.RequestID, now)
		if err != nil {
			return nil, err
		}
		f, err := st.S.Store.RevokeFamiliesForRequest(ctx, use.RequestID, now)
		if err != nil {
			return nil, err
		}
		if err := st.S.record(ctx, port.Caller{}, actCodeReuse, "denied", "code reused", "oidc_auth_request",
			use.RequestID.String(), map[string]any{"revoked_tokens": n, "revoked_families": f}); err != nil {
			return nil, err
		}
		return nil, oidc.ErrInvalidGrant().WithDescription("code already used")
	}
	if use.Expired {
		return nil, oidc.ErrInvalidGrant().WithDescription("code expired")
	}
	row, err := st.S.Store.AuthRequest(ctx, use.RequestID)
	if err != nil {
		return nil, err
	}
	return &authView{row: row}, nil
}

// SaveAuthCode は使わない（コードは IssueCode が作る）。
func (st *Storage) SaveAuthCode(context.Context, string, string) error {
	return oidc.ErrServerError().WithDescription("codes are issued by IssueCode")
}

// DeleteAuthRequest は使わない（期限切れは Cleanup が消す）。
func (st *Storage) DeleteAuthRequest(context.Context, string) error { return nil }

// CreateAccessToken は使わない。ライブラリの作るアクセストークンは typ が JWT になるので、
// トークンの応答は adapter の token が IssueAccessToken（typ at+jwt）で作る（06-FR-12）。
func (st *Storage) CreateAccessToken(context.Context, op.TokenRequest) (string, time.Time, error) {
	return "", time.Time{}, oidc.ErrServerError().WithDescription("access tokens are issued by the token endpoint")
}

// errNoRefresh は、ライブラリの経路でリフレッシュトークンを扱わないこと。トークンの口が RotateRefresh で扱う（06-FR-13）。
var errNoRefresh = oidc.ErrUnsupportedGrantType().WithDescription("refresh tokens are handled by the token endpoint")

func (st *Storage) CreateAccessAndRefreshTokens(context.Context, op.TokenRequest, string) (string, string, time.Time, error) {
	return "", "", time.Time{}, errNoRefresh
}

func (st *Storage) TokenRequestByRefreshToken(context.Context, string) (op.RefreshTokenRequest, error) {
	return nil, errNoRefresh
}

// TerminateSession は phase 3（ログアウト・Back-Channel Logout。06-FR-40・41）。
func (st *Storage) TerminateSession(context.Context, string, string) error {
	return oidc.ErrServerError().WithDescription("end session is not supported yet")
}

// RevokeToken は phase 3（取り消しのエンドポイントは作らない）。
func (st *Storage) RevokeToken(context.Context, string, string, string) *oidc.Error {
	return oidc.ErrUnsupportedGrantType().WithDescription("revocation is not supported yet")
}

func (st *Storage) GetRefreshTokenInfo(context.Context, string, string) (string, string, error) {
	return "", "", errNoRefresh
}

// SigningKey は現役の署名鍵。
func (st *Storage) SigningKey(ctx context.Context) (op.SigningKey, error) {
	k, err := st.S.SigningKey(ctx)
	if err != nil {
		return nil, err
	}
	return k, nil
}

func (st *Storage) SignatureAlgorithms(context.Context) ([]jose.SignatureAlgorithm, error) {
	return []jose.SignatureAlgorithm{jose.ES256}, nil
}

// KeySet は JWKS に出す公開鍵（新旧を並べる期間を含む。06-FR-53）。
func (st *Storage) KeySet(ctx context.Context) ([]op.Key, error) {
	ks, err := st.S.PublishedKeys(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]op.Key, 0, len(ks))
	for _, k := range ks {
		out = append(out, k)
	}
	return out, nil
}

// SetUserinfoFromScopes はスコープに応じたクレームを入れる（06-FR-21: 学籍番号・電話番号・健康情報は入れない）。
func (st *Storage) SetUserinfoFromScopes(ctx context.Context, ui *oidc.UserInfo, userID, clientID string, scopes []string) error {
	id, err := uuid.Parse(userID)
	if err != nil {
		return oidc.ErrAccessDenied()
	}
	p, err := st.S.Directory.Person(ctx, id)
	if err != nil {
		return err
	}
	if !p.Active {
		return oidc.ErrAccessDenied().WithDescription("account is not active")
	}
	cl, err := st.S.Store.Client(ctx, clientID)
	if err != nil {
		return oidc.ErrAccessDenied()
	}
	// sub はクライアントごとの形にする（06-FR-11）。ID トークンと UserInfo で同じ値になる
	sub, err := st.S.Subject(ctx, cl, id)
	if err != nil {
		return err
	}
	ui.Subject = sub
	for _, s := range scopes {
		switch s {
		case domain.ScopeProfile:
			ui.Name = p.DisplayName
		case domain.ScopeEmail:
			ui.Email = p.Email
			ui.EmailVerified = oidc.Bool(true)
		case domain.ScopeRoles:
			// kosensai:roles は Kosensai ID の管理者の印だけ（KOS の役割は KOS が持つ。06-FR-21）
			roles := []string{}
			if p.IsAdmin {
				roles = append(roles, "admin")
			}
			ui.AppendClaims("kosensai:roles", roles)
		case domain.ScopeFederations:
			// 連携している外部のアカウントの提供元の名前だけ（ID は出さない）。要求したクライアントにだけ入る
			fed := p.Federations
			if fed == nil {
				fed = []string{}
			}
			ui.AppendClaims("kosensai:federations", fed)
		case domain.ScopeOrgs:
			// TODO(06 §4-3): kosensai:memberships（当年度の参加ごとの団体）は後で入れる
		case domain.ScopeEdition:
			// TODO(06 §4-3): kosensai:edition（年度の番号と日程）は後で入れる
		}
	}
	return nil
}

// SetUserinfoFromToken はアクセストークン（jti）から、ユーザー情報を入れる。失効・期限切れは拒否する。
func (st *Storage) SetUserinfoFromToken(ctx context.Context, ui *oidc.UserInfo, tokenID, _, _ string) error {
	jti, err := uuid.Parse(tokenID)
	if err != nil {
		return oidc.ErrAccessDenied()
	}
	t, err := st.S.Store.Token(ctx, jti)
	if err != nil {
		return oidc.ErrAccessDenied()
	}
	if t.RevokedAt != nil || !st.S.now().Before(t.ExpiresAt) {
		return oidc.ErrAccessDenied().WithDescription("token is no longer valid")
	}
	return st.SetUserinfoFromScopes(ctx, ui, t.PersonID.String(), t.ClientID, t.Scopes)
}

// SetUserinfoFromRequest は ID トークンに sid（セッションごと・クライアントごとの値）を入れる（06-FR-10）。
// 値は session_id から作る派生の値で、セッションの id そのものは出さない。
func (st *Storage) SetUserinfoFromRequest(_ context.Context, ui *oidc.UserInfo, req op.IDTokenRequest, _ []string) error {
	v, ok := req.(*authView)
	if !ok {
		return nil
	}
	if v.row.SessionID != nil {
		ui.AppendClaims("sid", SessionSID(*v.row.SessionID, v.row.ClientID))
	}
	// 登録チケットでログインしたとき、招待の id を入れる（KOS が初期の属性を当てる。決定 6）
	if v.row.SignupInvite != "" && v.row.PersonID != nil {
		ui.AppendClaims(SignupClaim, v.row.SignupInvite)
	}
	return nil
}

// SessionSID はセッションとクライアントから、sid の値を作る（セッションの id は出さない）。
func SessionSID(session uuid.UUID, clientID string) string {
	h := sha256.Sum256([]byte("sid|" + session.String() + "|" + clientID))
	return b64(h[:16])
}

// GetPrivateClaimsFromScopes はアクセストークンの独自のクレーム（今は入れない）。
func (st *Storage) GetPrivateClaimsFromScopes(context.Context, string, string, []string) (map[string]any, error) {
	return nil, nil
}

// SetIntrospectionFromToken と private_key_jwt は phase 2・3。
func (st *Storage) SetIntrospectionFromToken(context.Context, *oidc.IntrospectionResponse, string, string, string) error {
	return oidc.ErrServerError().WithDescription("introspection is not supported yet")
}

// GetKeyByIDAndClientID は使わない（private_key_jwt は AuthenticateClient が登録の JWKS で確かめる。06-FR-08）。
func (st *Storage) GetKeyByIDAndClientID(context.Context, string, string) (*jose.JSONWebKey, error) {
	return nil, oidc.ErrInvalidClient().WithDescription("private_key_jwt is checked by the token endpoint")
}

func (st *Storage) ValidateJWTProfileScopes(context.Context, string, []string) ([]string, error) {
	return nil, oidc.ErrUnsupportedGrantType()
}

// Health は保存先の状態（今は常に正常。プールの確かめは起動時の readiness が行う）。
func (st *Storage) Health(context.Context) error { return nil }
