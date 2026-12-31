// Package app は KOS の ID の側のユースケース（SPEC-03 の KOS に残った部分）を持つ。
package app

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/rp/sessions"
	"github.com/fumikun/hr/services/system/internal/identity/domain"
)

// DormancyTarget は年度末の休眠の対象の1人（03-FR-72）。
type DormancyTarget struct {
	PersonID    uuid.UUID
	DisplayName string
}

// Store は identity の永続化（adapter/out/pg が実装する）。
type Store interface {
	// セッションの保存（POS と共通）
	sessions.Store

	PersonByEmail(ctx context.Context, email string) (*domain.Person, error)
	SetStatus(ctx context.Context, id uuid.UUID, s domain.Status) error
	// DevUsers は開発用ログインの一覧（今ログインできる人と、今の年度の役割）。SQL は一回
	DevUsers(ctx context.Context, now time.Time) ([]DevUser, error)

	RevokeAllSessions(ctx context.Context, personID uuid.UUID, now time.Time) (int, error)

	// ログインの途中の状態（pre_session。10分）。Kosensai ID へ往復するログインが使う
	PutPre(ctx context.Context, h []byte, data map[string]json.RawMessage, exp time.Time) error
	GetPre(ctx context.Context, h []byte, now time.Time) (map[string]json.RawMessage, error)

	// 二者承認（03-FR-65）と人の統合（10-FR-13）
	InsertDual(ctx context.Context, d *DualRequest) error
	DualByID(ctx context.Context, id uuid.UUID) (*DualRequest, error)
	ListPendingDual(ctx context.Context) ([]DualRequest, error)
	// DecideDual は、まだ決まっていない申請だけを決める。決めたら true
	DecideDual(ctx context.Context, id uuid.UUID, status string, approver *uuid.UUID, now time.Time) (bool, error)
	// MergePersons は drop の人の行を keep に付け替えて、drop を消す（同じトランザクションで呼ぶ）
	MergePersons(ctx context.Context, keep, drop uuid.UUID) error

	// DormancyTargets は年度末の休眠の対象を返す（03-FR-72。何も変えない）。年度がなければ ErrNotFound
	DormancyTargets(ctx context.Context, fy uuid.UUID, now time.Time) ([]DormancyTarget, error)
	// RetainedPersons は、年度 fy の休眠の対象でない人の id を返す（何も変えない。KOS が accounts へ送る一覧）
	RetainedPersons(ctx context.Context, fy uuid.UUID, now time.Time) ([]uuid.UUID, error)
	// NextPreparingFiscalYear は、作成中（prep）の年度のうち番号の小さいものを返す。なければ ErrNotFound
	NextPreparingFiscalYear(ctx context.Context) (uuid.UUID, int, error)

	// UpdatePersonProfile は人のメールと表示名を、Kosensai ID からの写しで変える
	UpdatePersonProfile(ctx context.Context, id uuid.UUID, email, displayName string) error

	// 代理操作（session_acting）。管理者のセッションが代理している人（なければ ok が false）
	ActingPerson(ctx context.Context, sessionID uuid.UUID) (personID uuid.UUID, ok bool, err error)
	SetActing(ctx context.Context, sessionID, personID uuid.UUID, now time.Time) error
	ClearActing(ctx context.Context, sessionID uuid.UUID) error
}
