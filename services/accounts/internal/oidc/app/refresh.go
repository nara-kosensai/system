package app

import (
	"context"
	"crypto/sha256"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
	"github.com/fumikun/hr/services/accounts/internal/oidc/port"
)

// newRefresh は不透明なリフレッシュトークンと、保存するハッシュを作る（06-FR-13）。
func newRefresh() (string, []byte, error) {
	raw, err := randomBytes(32)
	if err != nil {
		return "", nil, err
	}
	h := sha256.Sum256([]byte(b64(raw)))
	return b64(raw), h[:], nil
}

// refreshHash はトークンの文字列からハッシュを作る（保存と照合で同じ式）。
func refreshHash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// refreshIdleUntil は、今からの無操作の期限（系列の最長を超えない）。
func refreshIdleUntil(now, familyExp time.Time) time.Time {
	idle := now.Add(RefreshIdleTTL)
	if idle.After(familyExp) {
		return familyExp
	}
	return idle
}

// issueRefresh は新しい系列（family）の最初のリフレッシュトークンを作る（06-FR-13）。
func (s *Service) issueRefresh(ctx context.Context, cl domain.Client, person uuid.UUID, session, requestID *uuid.UUID,
	scopes, audience []string, jkt string, now time.Time) (string, error) {
	tok, hash, err := newRefresh()
	if err != nil {
		return "", err
	}
	famExp := now.Add(RefreshFamilyTTL)
	row := RefreshRow{ID: newID(), FamilyID: newID(), ClientID: cl.ID, PersonID: person, SessionID: session,
		AuthRequestID: requestID, Scopes: scopes, Audience: audience, IssuedAt: now,
		IdleExpiresAt: refreshIdleUntil(now, famExp), FamilyExpiresAt: famExp, DPoPJKT: jkt}
	if err := s.Store.InsertRefresh(ctx, row, hash); err != nil {
		return "", err
	}
	return tok, nil
}

// RotateRefresh はリフレッシュトークンを一度だけ使い、新しいリフレッシュトークンとアクセストークンを出す（06-FR-13）。
// 使用済みのものが来たら（再利用）、その系列をすべて失効させて拒む。無操作14日・系列30日を過ぎたものも拒む。
// resources が空なら、最初の発行のときの aud を使う。scopes が空なら、発行したときのスコープ。
// 束縛されたリフレッシュトークンは、同じ鍵の DPoP の証明がなければ使えない（jkt が違えば拒む。06-FR-14）。
// 束縛されていなければ、jkt（証明があれば）でアクセストークンだけを束縛する。
func (s *Service) RotateRefresh(ctx context.Context, cl domain.Client, token string, resources, scopes []string, jkt string) (
	refresh, access string, exp time.Time, outScopes []string, err error) {
	if !s.Ready() {
		return "", "", time.Time{}, nil, ErrUnavailable
	}
	var (
		reused   bool
		famID    uuid.UUID
		reuseNow time.Time
	)
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		row, err := s.Store.RefreshByHash(ctx, refreshHash(token))
		if IsNotFound(err) {
			return oidc.ErrInvalidGrant().WithDescription("refresh token is unknown")
		}
		if err != nil {
			return err
		}
		if row.ClientID != cl.ID {
			return oidc.ErrInvalidGrant().WithDescription("refresh token was issued to another client")
		}
		// 鍵の確かめは、使用済みの検知より前（違う鍵の要求で系列を失効させないため）
		if row.DPoPJKT != "" {
			if jkt == "" {
				return dpopError("DPoP proof is required for this refresh token")
			}
			if jkt != row.DPoPJKT {
				return oidc.ErrInvalidGrant().WithDescription("DPoP key does not match the refresh token")
			}
		}
		accessJKT := jkt
		if row.DPoPJKT != "" {
			accessJKT = row.DPoPJKT
		}
		now := s.now()
		if row.UsedAt != nil {
			// 使用済みのものが来た。盗まれた可能性があるので、系列をすべて失効させる（06-FR-13）
			reused, famID, reuseNow = true, row.FamilyID, now
			return nil
		}
		if row.RevokedAt != nil || !now.Before(row.IdleExpiresAt) || !now.Before(row.FamilyExpiresAt) {
			return oidc.ErrInvalidGrant().WithDescription("refresh token has expired or been revoked")
		}
		outScopes = row.Scopes
		if len(scopes) > 0 {
			for _, sc := range scopes {
				if !slices.Contains(row.Scopes, sc) {
					return oidc.ErrInvalidScope().WithDescription("scope was not granted to this refresh token")
				}
			}
			outScopes = scopes
		}
		aud := row.Audience
		if len(resources) > 0 {
			if aud, err = resourceAudience(cl, resources); err != nil {
				return err
			}
		}
		ok, err := s.Store.MarkRefreshUsed(ctx, row.ID, now)
		if err != nil {
			return err
		}
		if !ok {
			// 同時に使われた。使用済みと同じに扱う
			reused, famID, reuseNow = true, row.FamilyID, now
			return nil
		}
		tok, hash, err := newRefresh()
		if err != nil {
			return err
		}
		next := RefreshRow{ID: newID(), FamilyID: row.FamilyID, ClientID: row.ClientID, PersonID: row.PersonID,
			SessionID: row.SessionID, AuthRequestID: row.AuthRequestID, Scopes: row.Scopes, Audience: row.Audience,
			IssuedAt: now, IdleExpiresAt: refreshIdleUntil(now, row.FamilyExpiresAt), FamilyExpiresAt: row.FamilyExpiresAt,
			DPoPJKT: row.DPoPJKT}
		if err := s.Store.InsertRefresh(ctx, next, hash); err != nil {
			return err
		}
		refresh = tok
		access, exp, err = s.issueAccess(ctx, accessInput{Client: cl, Person: row.PersonID, Session: row.SessionID,
			Scopes: outScopes, Audience: aud, JKT: accessJKT})
		return err
	})
	if err != nil {
		return "", "", time.Time{}, nil, err
	}
	if reused {
		// 失効は別の操作として確定させる（上の操作が戻っても残す）
		if err := s.Runner.Run(ctx, func(ctx context.Context) error {
			n, err := s.Store.RevokeFamily(ctx, famID, reuseNow)
			if err != nil {
				return err
			}
			return s.record(ctx, port.Caller{}, actRefreshReuse, "denied", "refresh token reused", "oidc_refresh_family",
				famID.String(), map[string]any{"revoked_tokens": n})
		}); err != nil {
			return "", "", time.Time{}, nil, err
		}
		return "", "", time.Time{}, nil, oidc.ErrInvalidGrant().WithDescription("refresh token has already been used")
	}
	return refresh, access, exp, outScopes, nil
}
