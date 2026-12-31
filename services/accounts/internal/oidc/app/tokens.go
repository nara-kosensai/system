package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/google/uuid"
	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
)

// atJWT はアクセストークンの typ（RFC 9068。06-FR-12）。ライブラリは typ を JWT に固定するので、ここで作る。
const atJWT = "at+jwt"

// accessInput はアクセストークンを作る材料。
type accessInput struct {
	Client    domain.Client
	Person    uuid.UUID
	Session   *uuid.UUID
	RequestID *uuid.UUID // 認可コードから出したときだけ。コードの再利用で失効させるため
	Scopes    []string
	Audience  []string // 空ならクライアント自身の ID（06-FR-12）
	JKT       string   // DPoP の鍵の thumbprint（cnf.jkt）。空なら bearer（06-FR-14）
}

// resourceAudience は要求された resource（RFC 8707）を、登録で許されたものだけに絞る。許されないものは invalid_target。
func resourceAudience(cl domain.Client, resources []string) ([]string, error) {
	out := make([]string, 0, len(resources))
	for _, r := range resources {
		if !cl.ResourceAllowed(r) {
			return nil, oidc.ErrInvalidTarget().WithDescription("resource is not allowed for this client: %s", r)
		}
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	return out, nil
}

// issueAccess はアクセストークン（JWT・ES256・typ at+jwt・有効10分まで）を作って記録する（06-FR-12）。
// sub は、クライアントに出す形（仮名。内部のアプリは人の UUID）。ユーザー情報の照合は記録の person_id で行う。
func (s *Service) issueAccess(ctx context.Context, in accessInput) (string, time.Time, error) {
	if !s.Ready() {
		return "", time.Time{}, ErrUnavailable
	}
	now := s.now()
	exp := now.Add(in.Client.AccessTokenTTL)
	jti := newID()
	aud := in.Audience
	if len(aud) == 0 {
		aud = []string{in.Client.ID}
	}
	if err := s.Store.InsertToken(ctx, TokenRow{JTI: jti, AuthRequestID: in.RequestID, ClientID: in.Client.ID,
		PersonID: in.Person, SessionID: in.Session, Scopes: in.Scopes, Audience: aud, IssuedAt: now, ExpiresAt: exp, JKT: in.JKT}); err != nil {
		return "", time.Time{}, err
	}
	if in.Session != nil {
		// このクライアントが、このセッション（sid）で SSO したことを覚える（Back-Channel Logout。06-FR-41）
		if err := s.Store.RecordSessionClient(ctx, SessionClientRow{SessionID: *in.Session, ClientID: in.Client.ID,
			PersonID: in.Person, SID: SessionSID(*in.Session, in.Client.ID), CreatedAt: now}); err != nil {
			return "", time.Time{}, err
		}
	}
	sub, err := s.Subject(ctx, in.Client, in.Person)
	if err != nil {
		return "", time.Time{}, err
	}
	claims := oidc.NewAccessTokenClaims(s.Origin, sub, aud, exp, jti.String(), in.Client.ID, 0)
	claims.Claims = map[string]any{"scope": strings.Join(in.Scopes, " ")}
	if in.JKT != "" {
		claims.Claims["cnf"] = map[string]any{"jkt": in.JKT}
	}
	tok, err := s.signJWT(ctx, atJWT, claims)
	if err != nil {
		return "", time.Time{}, err
	}
	return tok, exp, nil
}

// IssueAccessToken は承認された認可要求から、既定の aud（クライアント自身）のアクセストークンを作る。
func (s *Service) IssueAccessToken(ctx context.Context, requestID uuid.UUID) (string, time.Time, error) {
	return s.IssueAccessTokenFor(ctx, requestID, nil)
}

// IssueAccessTokenFor は、resource（RFC 8707）で aud を決めてアクセストークンを作る（06-FR-12）。
func (s *Service) IssueAccessTokenFor(ctx context.Context, requestID uuid.UUID, resources []string) (string, time.Time, error) {
	row, cl, err := s.approvedRequest(ctx, requestID)
	if err != nil {
		return "", time.Time{}, err
	}
	aud, err := resourceAudience(cl, resources)
	if err != nil {
		return "", time.Time{}, err
	}
	reqID := row.ID
	return s.issueAccess(ctx, accessInput{Client: cl, Person: *row.PersonID, Session: row.SessionID, RequestID: &reqID,
		Scopes: row.Params.Scopes, Audience: aud})
}

// IssueCodeTokens は認可コードの交換で出すトークン（アクセストークンと、offline_access ならリフレッシュトークン）を、一つの操作で作る（06-FR-12・13）。
// jkt は DPoP の鍵の thumbprint（空なら bearer）。リフレッシュトークンも同じ鍵に束縛する（06-FR-14）。
func (s *Service) IssueCodeTokens(ctx context.Context, requestID uuid.UUID, resources []string, jkt string) (access string, exp time.Time, refresh string, err error) {
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		row, cl, err := s.approvedRequest(ctx, requestID)
		if err != nil {
			return err
		}
		aud, err := resourceAudience(cl, resources)
		if err != nil {
			return err
		}
		reqID := row.ID
		access, exp, err = s.issueAccess(ctx, accessInput{Client: cl, Person: *row.PersonID, Session: row.SessionID,
			RequestID: &reqID, Scopes: row.Params.Scopes, Audience: aud, JKT: jkt})
		if err != nil {
			return err
		}
		if slices.Contains(row.Params.Scopes, domain.ScopeOfflineAccess) {
			refresh, err = s.issueRefresh(ctx, cl, *row.PersonID, row.SessionID, &reqID, row.Params.Scopes, aud, jkt, s.now())
		}
		return err
	})
	return access, exp, refresh, err
}

// approvedRequest は答えの済んだ認可要求と、そのクライアントを読む（止めたクライアントと、停止された人は拒む）。
func (s *Service) approvedRequest(ctx context.Context, requestID uuid.UUID) (AuthRequestRow, domain.Client, error) {
	if !s.Ready() {
		return AuthRequestRow{}, domain.Client{}, ErrUnavailable
	}
	row, err := s.Store.AuthRequest(ctx, requestID)
	if err != nil {
		return AuthRequestRow{}, domain.Client{}, err
	}
	if row.PersonID == nil || row.AnsweredAt == nil {
		return AuthRequestRow{}, domain.Client{}, ErrNotAllowed
	}
	cl, err := s.Store.Client(ctx, row.ClientID)
	if err != nil {
		return AuthRequestRow{}, domain.Client{}, err
	}
	if cl.Disabled() {
		return AuthRequestRow{}, domain.Client{}, ErrNotAllowed
	}
	return row, cl, nil
}

// signJWT は ES256 で JWT を作る。typ は引数（at+jwt など）。鍵は現役の署名鍵を使う。
func (s *Service) signJWT(ctx context.Context, typ string, claims any) (string, error) {
	key, err := s.SigningKey(ctx)
	if err != nil {
		return "", err
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: &jose.JSONWebKey{Key: key.key, KeyID: key.kid}},
		(&jose.SignerOptions{}).WithType(jose.ContentType(typ)))
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	obj, err := signer.Sign(payload)
	if err != nil {
		return "", err
	}
	return obj.CompactSerialize()
}

// SignToken は署名つきの JWT（typ は既定の値の外の型。例: kosensai-event+jwt）を作る。Kosensai ID の署名鍵で署名する。
// KOS へのアカウントのイベントに使う（購読者の検証は JWKS）。
func (s *Service) SignToken(ctx context.Context, typ string, claims any) (string, error) {
	return s.signJWT(ctx, typ, claims)
}
