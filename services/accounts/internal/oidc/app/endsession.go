package app

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/zitadel/oidc/v3/pkg/oidc"
)

// EndSessionRequest は RP 起点のログアウトの要求（06-FR-40）。
type EndSessionRequest struct {
	IDTokenHint           string
	ClientID              string
	PostLogoutRedirectURI string
}

// EndSession は RP 起点のログアウトを行い、戻り先の URL を返す（空なら、ログアウト済みの画面へ送る）。
// id_token_hint は署名を確かめる（期限切れは許す）。その sid から、人のセッションを一つ終える。
// id_token_hint がなければ、どのセッションか決められないので拒む。
func (s *Service) EndSession(ctx context.Context, req EndSessionRequest) (string, error) {
	if !s.Ready() {
		return "", ErrUnavailable
	}
	if req.IDTokenHint == "" {
		return "", oidc.ErrInvalidRequest().WithDescription("id_token_hint is required")
	}
	aud, sub, sid, err := s.verifyHint(ctx, req.IDTokenHint)
	if err != nil {
		return "", err
	}
	if req.ClientID != "" && req.ClientID != aud {
		return "", oidc.ErrInvalidRequest().WithDescription("client_id does not match id_token_hint")
	}
	cl, err := s.Store.Client(ctx, aud)
	if IsNotFound(err) {
		return "", oidc.ErrInvalidRequest().WithDescription("unknown client in id_token_hint")
	}
	if err != nil {
		return "", err
	}
	// 戻り先は登録と完全一致のものだけ（06-FR-40）
	if req.PostLogoutRedirectURI != "" && !slices.Contains(cl.PostLogoutRedirectURIs, req.PostLogoutRedirectURI) {
		return "", oidc.ErrInvalidRequest().WithDescription("post_logout_redirect_uri is not registered for this client")
	}
	row, err := s.Store.SessionClientBySID(ctx, cl.ID, sid)
	switch {
	case IsNotFound(err):
		// 終わったあと、または記録のない sid（何もしない）
	case err != nil:
		return "", err
	default:
		want, err := s.Subject(ctx, cl, row.PersonID)
		if err != nil {
			return "", err
		}
		if want != sub {
			return "", oidc.ErrInvalidRequest().WithDescription("sub does not match the session")
		}
		if s.Ender == nil {
			return "", ErrUnavailable
		}
		if err := s.Ender.EndSession(ctx, row.PersonID, row.SessionID); err != nil {
			return "", err
		}
	}
	return req.PostLogoutRedirectURI, nil
}

// verifyHint は id_token_hint の署名を、今の署名鍵（公開の鍵）で確かめ、aud（クライアント）・sub・sid を返す。
// 期限は見ない（期限切れのヒントも使える）。発行者は自分のものだけ。
func (s *Service) verifyHint(ctx context.Context, hint string) (aud, sub, sid string, err error) {
	bad := oidc.ErrInvalidRequest().WithDescription("id_token_hint is not a valid ID token of this provider")
	obj, err := jose.ParseSigned(hint, []jose.SignatureAlgorithm{jose.ES256})
	if err != nil || len(obj.Signatures) != 1 {
		return "", "", "", bad
	}
	keys, err := s.PublishedKeys(ctx)
	if err != nil {
		return "", "", "", err
	}
	kid := obj.Signatures[0].Header.KeyID
	var payload []byte
	for _, k := range keys {
		if k.kid != kid {
			continue
		}
		if p, err := obj.Verify(k.pub); err == nil {
			payload = p
		}
		break
	}
	if payload == nil {
		return "", "", "", bad
	}
	var c struct {
		Issuer   string       `json:"iss"`
		Subject  string       `json:"sub"`
		Audience jwt.Audience `json:"aud"`
		Sid      string       `json:"sid"`
	}
	if err := json.Unmarshal(payload, &c); err != nil {
		return "", "", "", bad
	}
	if c.Issuer != s.Origin || len(c.Audience) != 1 || c.Subject == "" || c.Sid == "" {
		return "", "", "", bad
	}
	return c.Audience[0], c.Subject, c.Sid, nil
}
