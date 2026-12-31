package app

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
)

// clientAssertionType は private_key_jwt の assertion の種類（RFC 7523）。
const clientAssertionType = "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"

// ClientCredentials は要求に付いてきたクライアント認証の材料（HTTP の口が読んで渡す）。
type ClientCredentials struct {
	ClientID      string // form の client_id（公開クライアントは、これだけで名乗る）
	HasBasic      bool   // Authorization: Basic がある（client_secret_basic）
	BasicID       string
	BasicSecret   string
	Assertion     string // client_assertion（private_key_jwt）
	AssertionType string
	Unsupported   bool // client_secret をフォームで送った（client_secret_post は提供しない）
}

// invalidClient は認証の失敗（理由は外に出さない）。
func invalidClient() *oidc.Error {
	return oidc.ErrInvalidClient().WithDescription("client authentication failed")
}

// AuthenticateClient はトークン・PAR の要求のクライアントを確かめる（06-FR-08）。
// 登録の認証方式と違う方式の要求は拒む。audiences は private_key_jwt の aud に使ってよい値（発行者とトークンの口）。
func (s *Service) AuthenticateClient(ctx context.Context, cr ClientCredentials, audiences []string) (domain.Client, error) {
	if cr.Unsupported {
		return domain.Client{}, invalidClient()
	}
	switch {
	case cr.Assertion != "":
		return s.authenticateAssertion(ctx, cr, audiences)
	case cr.HasBasic:
		cl, err := s.Store.Client(ctx, cr.BasicID)
		if err != nil || cl.Disabled() || cl.AuthMethod != domain.AuthMethodBasic {
			return domain.Client{}, invalidClient()
		}
		hash, err := s.Store.ClientSecretHash(ctx, cr.BasicID)
		if err != nil || hash == "" || !verifySecret(cr.BasicSecret, hash) {
			return domain.Client{}, invalidClient()
		}
		return cl, nil
	case cr.ClientID != "":
		// 公開クライアントは PKCE だけで認証する（06-FR-08）
		cl, err := s.Store.Client(ctx, cr.ClientID)
		if err != nil || cl.Disabled() || cl.Kind != domain.KindPublic {
			return domain.Client{}, invalidClient()
		}
		return cl, nil
	}
	return domain.Client{}, invalidClient()
}

// authenticateAssertion は private_key_jwt を確かめる（RFC 7523。06-FR-08）。
// 署名（登録の JWKS）・iss = sub = client_id・aud（発行者かトークンの口）・exp（5分以内）・jti（60秒+exp の間は再使用させない）。
func (s *Service) authenticateAssertion(ctx context.Context, cr ClientCredentials, audiences []string) (domain.Client, error) {
	if cr.AssertionType != clientAssertionType {
		return domain.Client{}, invalidClient()
	}
	obj, err := jose.ParseSigned(cr.Assertion, clientAssertionAlgs)
	if err != nil || len(obj.Signatures) != 1 {
		return domain.Client{}, invalidClient()
	}
	// 署名の前に、名乗っているクライアントだけを見る（どの鍵で確かめるかを決めるため）
	var claims jwt.Claims
	if err := json.Unmarshal(obj.UnsafePayloadWithoutVerification(), &claims); err != nil || claims.Issuer == "" {
		return domain.Client{}, invalidClient()
	}
	if cr.ClientID != "" && cr.ClientID != claims.Issuer {
		return domain.Client{}, invalidClient()
	}
	cl, err := s.Store.Client(ctx, claims.Issuer)
	if err != nil || cl.Disabled() || cl.AuthMethod != domain.AuthMethodJWT {
		return domain.Client{}, invalidClient()
	}
	key, ok := jwksKey(cl.JWKS, obj.Signatures[0].Header)
	if !ok {
		return domain.Client{}, invalidClient()
	}
	payload, err := obj.Verify(key)
	if err != nil {
		return domain.Client{}, invalidClient()
	}
	// 署名を確かめたあとの中身で、残りを見る
	if err := json.Unmarshal(payload, &claims); err != nil {
		return domain.Client{}, invalidClient()
	}
	if claims.Subject != cl.ID {
		return domain.Client{}, invalidClient()
	}
	audOK := false
	for _, a := range audiences {
		if slices.Contains(claims.Audience, a) {
			audOK = true
		}
	}
	if !audOK {
		return domain.Client{}, invalidClient()
	}
	now := s.now()
	if claims.Expiry == nil {
		return domain.Client{}, invalidClient()
	}
	exp := claims.Expiry.Time()
	if !now.Before(exp) || exp.After(now.Add(assertionMaxLifetime)) || claims.ID == "" {
		return domain.Client{}, invalidClient()
	}
	// jti は exp の後も60秒覚え、同じ assertion の再使用を拒む（リプレイ）
	fresh, err := s.Store.RecordAssertionJTI(ctx, cl.ID, claims.ID, exp.Add(assertionJTIGrace))
	if err != nil {
		return domain.Client{}, err
	}
	if !fresh {
		return domain.Client{}, invalidClient()
	}
	return cl, nil
}

// jwksKey は登録の JWK Set から、assertion の鍵を選ぶ（kid が一致するもの。kid がなければ先頭）。
func jwksKey(raw json.RawMessage, h jose.Header) (any, bool) {
	var set jose.JSONWebKeySet
	if err := json.Unmarshal(raw, &set); err != nil {
		return nil, false
	}
	for _, k := range set.Keys {
		if h.KeyID != "" && k.KeyID != h.KeyID {
			continue
		}
		if k.Algorithm != "" && k.Algorithm != h.Algorithm {
			continue
		}
		return k.Key, true
	}
	return nil, false
}
