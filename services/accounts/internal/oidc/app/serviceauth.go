package app

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"
	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
)

// ServicePrincipal は、検査を通った内部 API の呼び出し元（サービスのクライアント）。
type ServicePrincipal struct {
	ClientID string
	Scopes   []string
}

// IssueServiceToken は client_credentials のアクセストークンを作る（サービスどうしの呼び出し）。
// 人はいない（sub はクライアントの ID）。aud は内部 API（domain.ServiceAudience）。リフレッシュトークンは出さない。
// 権限は登録のスコープ（accounts:buddycom.* だけ）に限る。service クライアントで、止めていないものだけ。
func (s *Service) IssueServiceToken(ctx context.Context, cl domain.Client, requested []string) (string, time.Duration, error) {
	if !s.Ready() {
		return "", 0, ErrUnavailable
	}
	if !cl.Service || cl.Disabled() {
		return "", 0, ErrNotAllowed
	}
	scopes := requested
	if len(scopes) == 0 {
		scopes = cl.AllowedScopes
	}
	for _, sc := range scopes {
		if !domain.IsServiceScope(sc) || !slices.Contains(cl.AllowedScopes, sc) {
			return "", 0, oidc.ErrInvalidScope().WithDescription("scope is not allowed for this client: %s", sc)
		}
	}
	now := s.now()
	ttl := cl.AccessTokenTTL
	claims := oidc.NewAccessTokenClaims(s.Origin, cl.ID, []string{domain.ServiceAudience}, now.Add(ttl),
		uuid.Must(uuid.NewV7()).String(), cl.ID, 0)
	// 発行・開始の時刻は、この Service の時計で入れる（ライブラリは実時計を入れるため）
	claims.IssuedAt, claims.NotBefore = oidc.FromTime(now), oidc.FromTime(now)
	claims.Claims = map[string]any{"scope": strings.Join(scopes, " ")}
	tok, err := s.signJWT(ctx, atJWT, claims)
	if err != nil {
		return "", 0, err
	}
	return tok, ttl, nil
}

// VerifyServiceToken は内部 API のアクセストークンを確かめる。署名（この発行者の鍵）・typ（at+jwt）・
// iss（この発行者）・aud（内部 API）・exp・そのクライアントが今も有効な service であること。失敗はすべて ErrNotAllowed。
func (s *Service) VerifyServiceToken(ctx context.Context, raw string) (ServicePrincipal, error) {
	if !s.Ready() || raw == "" {
		return ServicePrincipal{}, ErrNotAllowed
	}
	tok, err := jwt.ParseSigned(raw, []jose.SignatureAlgorithm{jose.ES256})
	if err != nil || len(tok.Headers) != 1 {
		return ServicePrincipal{}, ErrNotAllowed
	}
	if typ, _ := tok.Headers[0].ExtraHeaders[jose.HeaderKey("typ")].(string); typ != atJWT {
		return ServicePrincipal{}, ErrNotAllowed
	}
	keys, err := s.PublishedKeys(ctx)
	if err != nil {
		return ServicePrincipal{}, err
	}
	kid := tok.Headers[0].KeyID
	var pub any
	for _, k := range keys {
		if k.kid == kid {
			pub = k.pub
		}
	}
	if pub == nil {
		return ServicePrincipal{}, ErrNotAllowed
	}
	var std jwt.Claims
	var extra struct {
		Scope string `json:"scope"`
	}
	if err := tok.Claims(pub, &std, &extra); err != nil {
		return ServicePrincipal{}, ErrNotAllowed
	}
	// 時計のずれの許容は 0（既定の1分は使わない。発行者は同じ Kosensai ID で、token は10分まで）
	if err := std.ValidateWithLeeway(jwt.Expected{Issuer: s.Origin, AnyAudience: jwt.Audience{domain.ServiceAudience}, Time: s.now()}, 0); err != nil {
		return ServicePrincipal{}, ErrNotAllowed
	}
	cl, err := s.Store.Client(ctx, std.Subject)
	if err != nil || cl.Disabled() || !cl.Service {
		return ServicePrincipal{}, ErrNotAllowed
	}
	var scopes []string
	for _, sc := range strings.Fields(extra.Scope) {
		if !domain.IsServiceScope(sc) || !slices.Contains(cl.AllowedScopes, sc) {
			return ServicePrincipal{}, ErrNotAllowed
		}
		scopes = append(scopes, sc)
	}
	return ServicePrincipal{ClientID: cl.ID, Scopes: scopes}, nil
}
