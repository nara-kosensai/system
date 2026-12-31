// Package port は saml モジュールが他のモジュールに求める口（01-FR-02）。実装は internal/app の glue。
package port

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Caller は要求を出した、ログイン済みの人（SAML の応答を返す人）。
type Caller struct {
	PersonID  uuid.UUID
	SessionID uuid.UUID
	AAL       string   // aal1 | aal2
	AMR       []string // RFC 8176
	RequestID string   // 操作履歴の要求 ID
}

// Facts は人の状態（ログインの可否と、属性に出す名前）。
type Facts struct {
	Active bool // アカウントが有効か（停止・休眠は偽）
}

// Directory は人の状態を読む。
type Directory interface {
	PersonFacts(ctx context.Context, personID uuid.UUID) (Facts, error)
}

// Identity は人が使ってよい Buddycom の ID（取り消していない割り当てで、期間の中）。
type Identity struct {
	ID          uuid.UUID
	LoginID     string
	Kind        string // personal | teacher | shared
	DisplayName string
	Department  string // 共用の ID の管理部門の名前（なければ空）。personal は執行部・放送部の名前（08-FR-27）
	Title       string // 役職（なければ空。SAML の title 属性）
}

// Identities は人が使ってよい ID を返す（08-FR-20）。
type Identities interface {
	// UsableIdentities は人が今使ってよい ID（承認済み・未取り消し・有効期間の中・配布期間の中。08-FR-20・26）。
	// 判定は Kosensai ID の写し（buddycom_entitlement）だけで行う。KOS には問い合わせない（KOS が止まっても止まらないように）
	UsableIdentities(ctx context.Context, personID uuid.UUID, now time.Time) ([]Identity, error)
	// HasUnapproved は、有効期間の中で KOS が承認していない割り当てがあるか（拒否の理由を分けるため。08-FR-26）
	HasUnapproved(ctx context.Context, personID uuid.UUID, now time.Time) (bool, error)
}

// Periods は、使える割り当てはあるのに、どれも配布期間の外にあるかを返す（period-closed の理由。08-FR-20）。
type Periods interface {
	Closed(ctx context.Context, personID uuid.UUID, now time.Time) (bool, error)
}

// Sessions はセッションの本人確認の時刻を返す（AuthnInstant）。
type Sessions interface {
	SessionAuthTime(ctx context.Context, sessionID uuid.UUID) (time.Time, error)
}

// Tenant はテナントのドメイン（NameID の @ より後ろ）。
type Tenant interface {
	TenantDomain(ctx context.Context) (string, error)
}

// LoginRecord は Buddycom へのログインの発行・拒否の記録（buddycom_login）。
type LoginRecord struct {
	IdentityID *uuid.UUID
	PersonID   uuid.UUID
	Result     string // issued | denied
	Reason     string
	SessionID  *uuid.UUID
	At         time.Time
}

// LoginLog は発行・拒否の記録を書く。応答と同じトランザクションで呼ぶ。
type LoginLog interface {
	RecordLogin(ctx context.Context, in LoginRecord) error
}

// DualRequest は二者承認の申請の要約（申請の結果を返すのに使う）。
type DualRequest struct {
	ID          uuid.UUID
	Action      string
	Status      string
	RequestedBy uuid.UUID
	RequestedAt time.Time
}

// Dual は二者承認の申請を作る口（identity の二者承認に載せる。承認の操作は saml の ApplyDual）。
// data は操作の中身（JSON）。承認の操作は、この申請と同じ相手で行われる。
type Dual interface {
	Request(ctx context.Context, c Caller, action string, data []byte) (DualRequest, error)
}

// Admins は有効な管理者の人の id を返す（証明書の期限の通知の宛先。08-FR-41）。
type Admins interface {
	ActiveAdmins(ctx context.Context) ([]uuid.UUID, error)
}

// Notifier は本人の受信箱に項目を入れる。重要な項目なので、メールも送られる（08-FR-41）。
type Notifier interface {
	Notify(ctx context.Context, person uuid.UUID, title, body string) error
}
