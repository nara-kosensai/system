// Package app は ID 基盤のユースケース（SPEC-03）を持つ。
package app

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
)

// Passkey は登録済みのパスキー。
type Passkey struct {
	ID             uuid.UUID
	PersonID       uuid.UUID
	CredentialID   []byte
	PublicKey      []byte
	SignCount      uint32
	Transports     []string
	BackupEligible bool
	BackupState    bool
	AAGUID         uuid.UUID
	Nickname       string
	FlaggedAt      *time.Time
	LastUsedAt     *time.Time
	CreatedAt      time.Time
}

// Federated は外部の ID との結び付け。
type Federated struct {
	ID       uuid.UUID
	PersonID uuid.UUID
	Provider string
	Tenant   string
	Subject  string
	LinkedAt time.Time
}

// DormancyTarget は年度末の休眠の対象の1人（03-FR-72）。
type DormancyTarget struct {
	PersonID    uuid.UUID
	DisplayName string
}

// SessionRow はセッションと、その人。
type SessionRow struct {
	Session *domain.Session
	Person  *domain.Person
}

// SessionInfo は自分のセッションの一覧の1行。
type SessionInfo struct {
	ID          uuid.UUID
	DeviceLabel string
	AAL         string
	CreatedAt   time.Time
	LastSeenAt  time.Time
}

// Store は identity の永続化（adapter/out/pg が実装する）。
type Store interface {
	PersonByID(ctx context.Context, id uuid.UUID) (*domain.Person, error)
	// SearchPeople は名前かメールに q を含む人を探す（退会した人は含まない）
	SearchPeople(ctx context.Context, q string, limit int) ([]PersonHit, error)
	PersonByEmail(ctx context.Context, email string) (*domain.Person, error)
	PersonByWebAuthnHandle(ctx context.Context, h []byte) (*domain.Person, error)
	SetWebAuthnHandle(ctx context.Context, id uuid.UUID, h []byte) error
	SetStatus(ctx context.Context, id uuid.UUID, s domain.Status) error
	// WithdrawAccount は退会（匿名化と、ログインの手段・連携・割り当ての削除）を同じトランザクションで行う。変えたら true（冪等）
	WithdrawAccount(ctx context.Context, id uuid.UUID, anonEmail, anonName string, now time.Time) (bool, error)
	// FederatedProviders は連携している外部のアカウントの提供元の名前（ID は含めない）
	FederatedProviders(ctx context.Context, id uuid.UUID) ([]string, error)
	// Activated は既存のアクティベートの規則（管理者・幹部・本人・部門）で有効かを返す（03-FR-02）
	Activated(ctx context.Context, p *domain.Person, now time.Time) (bool, error)

	Passkeys(ctx context.Context, personID uuid.UUID) ([]Passkey, error)
	PasskeyByCredentialID(ctx context.Context, credID []byte) (*Passkey, error)
	InsertPasskey(ctx context.Context, p *Passkey) error
	UsePasskey(ctx context.Context, id uuid.UUID, signCount uint32, backupState bool, now time.Time) error
	FlagPasskey(ctx context.Context, id uuid.UUID, now time.Time) error
	RenamePasskey(ctx context.Context, personID, id uuid.UUID, name string) error
	DeletePasskey(ctx context.Context, personID, id uuid.UUID) error
	// CountCredentials はログイン手段の数（パスキー + 外部の ID）
	CountCredentials(ctx context.Context, personID uuid.UUID) (int, error)

	FederatedBySubject(ctx context.Context, provider, tenant, subject string) (*Federated, error)
	FederatedOf(ctx context.Context, personID uuid.UUID, provider string) (*Federated, error)
	InsertFederated(ctx context.Context, f *Federated) error
	TouchFederated(ctx context.Context, id uuid.UUID, now time.Time) error

	InsertSession(ctx context.Context, s *domain.Session, tokenHash []byte, ip string) error
	SessionByTokenHash(ctx context.Context, h []byte) (*SessionRow, error)
	SessionByID(ctx context.Context, id uuid.UUID) (*domain.Session, error)
	TouchSession(ctx context.Context, id uuid.UUID, now time.Time) error
	// ReplaceSessionToken は要素の追加とセッション ID（トークン）の作り直し（03-FR-52）
	ReplaceSessionToken(ctx context.Context, s *domain.Session, newHash []byte) error
	RevokeSession(ctx context.Context, personID, id uuid.UUID, now time.Time) error
	RevokeAllSessions(ctx context.Context, personID uuid.UUID, now time.Time) (int, error)
	ListSessions(ctx context.Context, personID uuid.UUID, now time.Time) ([]SessionInfo, error)

	PutPre(ctx context.Context, h []byte, data map[string]json.RawMessage, exp time.Time) error
	GetPre(ctx context.Context, h []byte, now time.Time) (map[string]json.RawMessage, error)

	// 二者承認（03-FR-65）と人の統合（10-FR-13）
	InsertDual(ctx context.Context, d *DualRequest) error
	DualByID(ctx context.Context, id uuid.UUID) (*DualRequest, error)
	ListPendingDual(ctx context.Context) ([]DualRequest, error)
	// DecideDual は、まだ決まっていない申請だけを決める。決めたら true
	DecideDual(ctx context.Context, id uuid.UUID, status string, approver *uuid.UUID, now time.Time) (bool, error)
	// UpsertAccount は KOS（サービス）が渡した id の人を作る（作ったら created）か、メールと表示名を更新する。
	// 退会（withdrawn）の人は変えない（ErrConflict）。メールが別の人のものなら ErrConflict
	UpsertAccount(ctx context.Context, id uuid.UUID, email, displayName string, now time.Time) (created bool, err error)
	// ActivateAccount は人のアクティベートの日時を、まだなければ now に決める（KOS が作った人が登録を終えたとき）
	ActivateAccount(ctx context.Context, id uuid.UUID, now time.Time) error
	// CreatePerson は登録チケット（Microsoft の初回のログイン）で人を作る（有効な人として。アクティベート済み）
	CreatePerson(ctx context.Context, email, displayName string, now time.Time) (*domain.Person, error)
	// FederatedList は人の連携の一覧（連携の画面）
	FederatedList(ctx context.Context, personID uuid.UUID) ([]Federated, error)
	// DeleteFederated は人の連携を1つ外す
	DeleteFederated(ctx context.Context, personID, id uuid.UUID) error

	// RetainedGeneratedAt は KOS が送った今の一覧の作られた時刻を返す（一覧がなければ ok=false）。行を錠で押さえる（同じトランザクションで呼ぶ）
	RetainedGeneratedAt(ctx context.Context) (generatedAt time.Time, ok bool, err error)
	// ReplaceRetained は今の一覧を ids で全部置き換える（同じトランザクションで呼ぶ）
	ReplaceRetained(ctx context.Context, ids []uuid.UUID, generatedAt, now time.Time) error
	// DormancyTargets は年度末の休眠の対象を返す（03-FR-72。何も変えない）。今の一覧にない人
	DormancyTargets(ctx context.Context, now time.Time) ([]DormancyTarget, error)
	// MarkDormant は対象の人を休眠にして、その id を返す（同じトランザクションで呼ぶ）
	MarkDormant(ctx context.Context, now time.Time) ([]uuid.UUID, error)

	// Hit は固定窓のレート制限の数を1つ増やし、窓の中の数を返す
	Hit(ctx context.Context, key string, window time.Duration, now time.Time) (int, error)
}
