// Package app は操作履歴の閲覧（SPEC-09 09-FR-45）と、保存期間の規則（09-FR-46）。
package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/audit/port"
)

// 一度に返す件数の既定と上限（09-FR-45）
const (
	DefaultLimit = 100
	MaxLimit     = 500
)

// Event は閲覧に出す操作履歴の1件。IP と セッションは出さない。
type Event struct {
	Seq           int64
	ID            uuid.UUID
	At            time.Time
	ActorPersonID string // なければ空
	ActorName     string // 人の表示名。人が消えていれば空
	Action        string
	ResourceKind  string
	ResourceID    string
	Result        string
	Reason        string
	RequestID     string
	Changes       map[string]any
}

// Search は管理者の検索の条件。From は含み、To は含まない。
type Search struct {
	Action       string
	ResourceKind string
	ResourceID   string
	Actor        *uuid.UUID
	From, To     *time.Time
	Since        time.Time // 管理者になった日時。これより前の記録は見せない
	Before       int64     // 0 なら最新から。あれば seq がこれより小さいものだけ
	Limit        int
}

// Store は操作履歴の読み出し。PostgreSQL 実装は adapter/out/pg にある。
type Store interface {
	// Search は新しい順に返す
	Search(ctx context.Context, q Search) ([]Event, error)
	// Mine は本人に関する記録（自分が主体、または自分が資源）を新しい順に返す
	Mine(ctx context.Context, personID uuid.UUID, before int64, limit int) ([]Event, error)
	// Anchors は新しい日から最大 limit 件の検証の記録を返す
	Anchors(ctx context.Context, limit int) ([]port.Anchor, error)
}

// Service は操作履歴の閲覧のユースケース。
type Service struct {
	Store Store
}

// Limit は件数を既定と上限の中に収める。
func Limit(n int) int {
	if n <= 0 {
		return DefaultLimit
	}
	if n > MaxLimit {
		return MaxLimit
	}
	return n
}

// Search は管理者の検索。admin_since が分からなければ何も返さない（閉じた側に倒す）。
func (s *Service) Search(ctx context.Context, adminSince *time.Time, q Search) ([]Event, error) {
	if adminSince == nil {
		return nil, nil
	}
	q.Since = *adminSince
	q.Limit = Limit(q.Limit)
	return s.Store.Search(ctx, q)
}

// Mine は本人の記録を返す。
func (s *Service) Mine(ctx context.Context, personID uuid.UUID, before int64, limit int) ([]Event, error) {
	return s.Store.Mine(ctx, personID, before, Limit(limit))
}

// Anchors は検証の記録（新しい日から30件）を返す。
func (s *Service) Anchors(ctx context.Context) ([]port.Anchor, error) {
	return s.Store.Anchors(ctx, 30)
}
