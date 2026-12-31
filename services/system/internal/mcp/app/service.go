// Package app は AI アプリ（MCP）の接続のユースケース（許可・交換・更新・確かめ・一覧・取り消し・掃除）。
package app

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"time"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/libs/go/rp/principal"
	"github.com/fumikun/hr/libs/go/rp/session"
	"github.com/fumikun/hr/services/system/internal/mcp/domain"
)

// Row は接続の行（秘密の値は SHA-256 だけ。nil は NULL）。
type Row struct {
	ID               uuid.UUID
	PersonID         uuid.UUID
	RedirectURI      string
	CodeChallenge    string
	CodeHash         []byte
	CodeExpiresAt    time.Time
	AccessHash       []byte
	AccessExpiresAt  *time.Time
	RefreshHash      []byte
	RefreshPrevHash  []byte
	RefreshExpiresAt *time.Time
	CreatedAt        time.Time
	LastUsedAt       *time.Time
	RevokedAt        *time.Time
}

// Tokens は発行したトークンの SHA-256 と期限。
type Tokens struct {
	AccessHash, RefreshHash []byte
	AccessExpires           time.Time
	RefreshExpires          time.Time
}

// Store は接続の永続化（adapter/out/pg が満たす）。見つからなければ domain.ErrNotFound。
type Store interface {
	// InsertCode は認可コードの行を作る（まだトークンはない）
	InsertCode(ctx context.Context, r Row) error
	// LockByCode は認可コードの行を FOR UPDATE で取る
	LockByCode(ctx context.Context, codeHash []byte) (Row, error)
	// LockByRefresh は現在のリフレッシュトークンの行を FOR UPDATE で取る
	LockByRefresh(ctx context.Context, refreshHash []byte) (Row, error)
	// LockByPrevRefresh は一つ前のリフレッシュトークンの行を FOR UPDATE で取る
	LockByPrevRefresh(ctx context.Context, refreshHash []byte) (Row, error)
	// ByAccess はアクセストークンの行を取る
	ByAccess(ctx context.Context, accessHash []byte) (Row, error)
	// UseCode は認可コードを使用済みにする（code_hash を NULL に）
	UseCode(ctx context.Context, id uuid.UUID) error
	// SetTokens はトークンを入れる。prevRefresh は一つ前のリフレッシュトークン（nil なら NULL）
	SetTokens(ctx context.Context, id uuid.UUID, t Tokens, prevRefresh []byte) error
	// TouchUsed は最後の利用の時刻を、5分に一度だけ更新する
	TouchUsed(ctx context.Context, id uuid.UUID, now time.Time) error
	// List は、その人の有効な接続（取り消し・期限切れ・トークン未発行を除く）を新しい順に返す
	List(ctx context.Context, person uuid.UUID, now time.Time) ([]Row, error)
	// Revoke は、その人の接続を取り消す。無ければ domain.ErrNotFound
	Revoke(ctx context.Context, person, id uuid.UUID, now time.Time) error
	// RevokeAll は、その人の接続を全部取り消す（件数を返す）
	RevokeAll(ctx context.Context, person uuid.UUID, now time.Time) (int, error)
	// Cleanup は消してよい行を消す（件数を返す）
	Cleanup(ctx context.Context, now time.Time) (int64, error)
}

// People は、人が今、管理者として MCP を使えるかを確かめる（停止・管理者でない・ログインできない人は ErrNotUsable）。
// 返す主体の SessionID は空（呼び出し側が接続の id を入れる）。
type People interface {
	Usable(ctx context.Context, person uuid.UUID, now time.Time) (*principal.Principal, error)
}

// Service は接続のユースケース。
type Service struct {
	Store    Store
	People   People
	Runner   tx.Runner
	Clock    clock.Clock
	IDs      idgen.Generator
	Audit    auditport.Recorder
	Log      *slog.Logger
	Origin   string   // KOS の origin（iss と、MCP の URL の元）
	Redirect []string // 許す戻り先（設定の URL）
}

// ServerURL は MCP の URL（resource）。
func (s *Service) ServerURL() string { return s.Origin + "/mcp" }

// Issued は発行したトークン（平文。この応答だけで返す）。
type Issued struct {
	AccessToken    string
	AccessExpires  time.Time
	RefreshToken   string
	RefreshExpires time.Time
}

// AuthRequest は認可の要求（画面の URL のクエリ）。
type AuthRequest struct {
	ResponseType, ClientID, RedirectURI, CodeChallenge, CodeChallengeMethod, State, Resource string
}

// Connection は一覧に出す接続。
type Connection struct {
	ID         uuid.UUID
	App        string
	CreatedAt  time.Time
	LastUsedAt *time.Time
	ExpiresAt  time.Time
}

// Authorize は管理者の許可を記録し、戻り先の URL（認可コードつき）を返す（24-FR-11）。
// 使えない要求は ErrInvalidRequest（戻り先へは飛ばさない）。
func (s *Service) Authorize(ctx context.Context, person uuid.UUID, req AuthRequest, m principal.Meta) (string, error) {
	if req.ResponseType != "code" || req.ClientID != domain.ClientID || req.CodeChallengeMethod != "S256" ||
		!domain.ValidChallenge(req.CodeChallenge) || (req.Resource != "" && req.Resource != s.ServerURL()) ||
		!domain.RedirectAllowed(req.RedirectURI, s.Redirect) {
		return "", domain.ErrInvalidRequest
	}
	now := s.Clock.Now()
	code, h := session.NewToken()
	id := s.IDs.New()
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		if _, err := s.People.Usable(ctx, person, now); err != nil {
			return err
		}
		if err := s.Store.InsertCode(ctx, Row{ID: id, PersonID: person, RedirectURI: req.RedirectURI, CodeChallenge: req.CodeChallenge,
			CodeHash: h, CodeExpiresAt: now.Add(domain.CodeTTL), CreatedAt: now}); err != nil {
			return err
		}
		return s.audit(ctx, person, id, m, "mcp.connect", "success", map[string]any{"app": domain.AppName(req.RedirectURI)})
	})
	if err != nil {
		return "", err
	}
	u, err := url.Parse(req.RedirectURI)
	if err != nil {
		return "", domain.ErrInvalidRequest
	}
	q := u.Query()
	q.Set("code", code)
	if req.State != "" {
		q.Set("state", req.State)
	}
	q.Set("iss", s.Origin)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Exchange は認可コードをトークンに換える（一度だけ）。PKCE や戻り先が合わないときも、コードは使用済みにして invalid_grant を返す。
func (s *Service) Exchange(ctx context.Context, code, verifier, redirectURI, clientID, resource string) (Issued, error) {
	var out Issued
	var bad error
	now := s.Clock.Now()
	err := s.Runner.Run(tx.WithSystem(ctx), func(ctx context.Context) error {
		if clientID != domain.ClientID {
			bad = domain.ErrInvalidClient
			return nil
		}
		row, err := s.Store.LockByCode(ctx, session.HashToken(code))
		if errors.Is(err, domain.ErrNotFound) {
			bad = domain.ErrInvalidGrant
			return nil
		}
		if err != nil {
			return err
		}
		// 一度だけ。合わなくても使用済みにし、その更新は commit する（総当たりを防ぐ）
		if err := s.Store.UseCode(ctx, row.ID); err != nil {
			return err
		}
		if now.After(row.CodeExpiresAt) || row.RevokedAt != nil || row.RedirectURI != redirectURI ||
			!domain.VerifyPKCE(verifier, row.CodeChallenge) || (resource != "" && resource != s.ServerURL()) {
			bad = domain.ErrInvalidGrant
			return nil
		}
		if ok, err := s.usable(ctx, row.PersonID, now); err != nil || !ok {
			if bad = domain.ErrInvalidGrant; err != nil {
				return err
			}
			return nil
		}
		t, iss := newTokens(now)
		if err := s.Store.SetTokens(ctx, row.ID, t, nil); err != nil {
			return err
		}
		out = iss
		return nil
	})
	if err != nil {
		return Issued{}, err
	}
	if bad != nil {
		return Issued{}, bad
	}
	return out, nil
}

// Refresh はリフレッシュトークンを取り替える（使うたびに新しく、期限を延ばす）。
// 一つ前のものが使われたら、取り替えの直後の1分だけは受け、それ以外は接続ごと取り消す（24-FR-13）。
func (s *Service) Refresh(ctx context.Context, refresh, clientID, resource string) (Issued, error) {
	var out Issued
	var bad error
	now := s.Clock.Now()
	err := s.Runner.Run(tx.WithSystem(ctx), func(ctx context.Context) error {
		if clientID != domain.ClientID {
			bad = domain.ErrInvalidClient
			return nil
		}
		if resource != "" && resource != s.ServerURL() {
			bad = domain.ErrInvalidGrant
			return nil
		}
		h := session.HashToken(refresh)
		row, err := s.Store.LockByRefresh(ctx, h)
		if err == nil {
			if !s.refreshable(row, now) {
				bad = domain.ErrInvalidGrant
				return nil
			}
			if ok, err := s.usable(ctx, row.PersonID, now); err != nil || !ok {
				if bad = domain.ErrInvalidGrant; err != nil {
					return err
				}
				return nil
			}
			out, err = s.rotate(ctx, row, now)
			return err
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		prev, err := s.Store.LockByPrevRefresh(ctx, h)
		if errors.Is(err, domain.ErrNotFound) {
			bad = domain.ErrInvalidGrant
			return nil
		}
		if err != nil {
			return err
		}
		// 前のものが使われた。取り替えの直後の1分なら、通信の失敗とみなして受ける。それ以外は使い回しとして接続ごと取り消す
		rotatedAt := time.Time{}
		if prev.AccessExpiresAt != nil {
			rotatedAt = prev.AccessExpiresAt.Add(-domain.AccessTTL)
		}
		if prev.RevokedAt == nil && !rotatedAt.IsZero() && !now.Before(rotatedAt) && now.Sub(rotatedAt) <= domain.RotationGap {
			if ok, err := s.usable(ctx, prev.PersonID, now); err != nil || !ok {
				if bad = domain.ErrInvalidGrant; err != nil {
					return err
				}
				return nil
			}
			out, err = s.rotate(ctx, prev, now)
			return err
		}
		if err := s.Store.Revoke(ctx, prev.PersonID, prev.ID, now); err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		bad = domain.ErrInvalidGrant
		return nil
	})
	if err != nil {
		return Issued{}, err
	}
	if bad != nil {
		return Issued{}, bad
	}
	return out, nil
}

// usable は人が今使えるかを返す。使えない（ErrNotUsable）のは false、DB の障害などは err を返す。
func (s *Service) usable(ctx context.Context, person uuid.UUID, now time.Time) (bool, error) {
	_, err := s.People.Usable(ctx, person, now)
	if errors.Is(err, domain.ErrNotUsable) {
		return false, nil
	}
	return err == nil, err
}

// refreshable は、行のリフレッシュトークンが今も使えるかを返す（取り消し・期限切れを除く）。
func (s *Service) refreshable(r Row, now time.Time) bool {
	return r.RevokedAt == nil && r.RefreshExpiresAt != nil && now.Before(*r.RefreshExpiresAt)
}

// rotate は、現在のリフレッシュトークンを一つ前に移して、新しいトークンを発行する。
func (s *Service) rotate(ctx context.Context, r Row, now time.Time) (Issued, error) {
	t, iss := newTokens(now)
	if err := s.Store.SetTokens(ctx, r.ID, t, r.RefreshHash); err != nil {
		return Issued{}, err
	}
	return iss, nil
}

// newTokens は新しいアクセストークンとリフレッシュトークンを作る（平文と、保存する値）。
func newTokens(now time.Time) (Tokens, Issued) {
	at, ah := session.NewToken()
	rt, rh := session.NewToken()
	t := Tokens{AccessHash: ah, RefreshHash: rh, AccessExpires: now.Add(domain.AccessTTL), RefreshExpires: now.Add(domain.RefreshTTL)}
	return t, Issued{AccessToken: at, AccessExpires: t.AccessExpires, RefreshToken: rt, RefreshExpires: t.RefreshExpires}
}

// Verify はアクセストークンを確かめ、その人（管理者として使える人）と期限を返す。
// 人の状態と管理者かどうかは、毎回 DB で確かめる（24-FR-14）。使えないものは auth.ErrInvalidToken に当たる。
func (s *Service) Verify(ctx context.Context, accessToken string) (*principal.Principal, time.Time, error) {
	var out *principal.Principal
	var exp time.Time
	now := s.Clock.Now()
	err := s.Runner.Run(tx.WithSystem(ctx), func(ctx context.Context) error {
		row, err := s.Store.ByAccess(ctx, session.HashToken(accessToken))
		if errors.Is(err, domain.ErrNotFound) {
			return ErrInvalidToken
		}
		if err != nil {
			return err
		}
		if row.RevokedAt != nil || row.AccessExpiresAt == nil || !now.Before(*row.AccessExpiresAt) {
			return ErrInvalidToken
		}
		p, err := s.People.Usable(ctx, row.PersonID, now)
		if errors.Is(err, domain.ErrNotUsable) {
			return ErrInvalidToken
		}
		if err != nil {
			return err
		}
		if err := s.Store.TouchUsed(ctx, row.ID, now); err != nil {
			return err
		}
		p.SessionID = row.ID
		p.AAL = string(session.AAL1)
		out, exp = p, *row.AccessExpiresAt
		return nil
	})
	if err != nil {
		return nil, time.Time{}, err
	}
	return out, exp, nil
}

// List は、その人の有効な接続の一覧。
func (s *Service) List(ctx context.Context, person uuid.UUID) ([]Connection, error) {
	rows, err := s.Store.List(ctx, person, s.Clock.Now())
	if err != nil {
		return nil, err
	}
	out := make([]Connection, 0, len(rows))
	for _, r := range rows {
		c := Connection{ID: r.ID, App: domain.AppName(r.RedirectURI), CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt}
		if r.RefreshExpiresAt != nil {
			c.ExpiresAt = *r.RefreshExpiresAt
		}
		out = append(out, c)
	}
	return out, nil
}

// Revoke は、その人の接続を取り消す（他人のものは domain.ErrNotFound）。
func (s *Service) Revoke(ctx context.Context, person, id uuid.UUID, m principal.Meta) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.Revoke(ctx, person, id, s.Clock.Now()); err != nil {
			return err
		}
		return s.audit(ctx, person, id, m, "mcp.revoke", "success", nil)
	})
}

// RevokeAll は、その人の接続を全部取り消す（人のセッションの一括の失効と同じ時に使う。24-FR-14）。
func (s *Service) RevokeAll(ctx context.Context, person uuid.UUID) (int, error) {
	return s.Store.RevokeAll(ctx, person, s.Clock.Now())
}

// Cleanup は消してよい行を消す（期限切れ・取り消しから7日。期限切れで未使用の認可コードは、すぐ）。
func (s *Service) Cleanup(ctx context.Context) error {
	return s.Runner.Run(tx.WithSystem(ctx), func(ctx context.Context) error {
		_, err := s.Store.Cleanup(ctx, s.Clock.Now())
		return err
	})
}

// ErrInvalidToken は、アクセストークンが使えないとき（SDK の auth.ErrInvalidToken に当たる。http 層で包む）。
var ErrInvalidToken = errors.New("mcp: invalid access token")

func (s *Service) audit(ctx context.Context, person, id uuid.UUID, m principal.Meta, action, result string, changes map[string]any) error {
	return s.Audit.Record(ctx, auditport.Event{ActorPersonID: person, ActorSessionID: uuid.Nil, Action: action,
		ResourceKind: "mcp_connection", ResourceID: id.String(), Result: result, RequestID: m.RequestID, IP: m.IP, Changes: changes})
}
