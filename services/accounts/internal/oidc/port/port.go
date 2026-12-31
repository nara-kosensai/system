// Package port は OpenID Connect の Provider が ほかの module から受ける口（SPEC-06）。
// 実装は internal/app の glue が作る（identity の二者承認・セッション・人の表）。
package port

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Caller は操作する人（ログイン中の管理者）。
type Caller struct {
	PersonID  uuid.UUID
	SessionID uuid.UUID
	AAL       string
	AMR       []string
	RequestID string
}

// DualRequest は二者承認の申請の要約。
type DualRequest struct {
	ID          uuid.UUID
	Action      string
	Status      string
	RequestedBy uuid.UUID
	RequestedAt time.Time
}

// Dual は二者承認の申請を作る（承認と操作は identity の二者承認が行う。06-FR-50）。
type Dual interface {
	Request(ctx context.Context, c Caller, action, note string, data []byte) (DualRequest, error)
}

// Login は今のログインの状態（セッション）。
type Login struct {
	PersonID  uuid.UUID
	SessionID uuid.UUID
	AAL       string   // aal1 または aal2
	AMR       []string // 認証の方法（pwd・hwk・otp など）
	AuthTime  time.Time
	// SignupInvite は、このログインが登録チケット（KOS の招待の id）で行われたときの値（空なら無し）
	SignupInvite string
}

// Sessions は今のログインを返す。ログインしていなければ nil（06-FR-07）。
type Sessions interface {
	Current(ctx context.Context) (*Login, error)
}

// SessionEnder は人のセッションを終える（RP 起点のログアウト。06-FR-40）。実装は identity の glue が作る。
// 終えたときに、identity が Back-Channel Logout の元になるイベントを出す（06-FR-41）。
type SessionEnder interface {
	EndSession(ctx context.Context, person, session uuid.UUID) error
}

// Person は RP に出してよい人の情報（スコープの範囲だけを使う）。学籍番号・電話番号・健康情報は含めない（06-FR-21）。
type Person struct {
	ID          uuid.UUID
	Email       string
	DisplayName string
	IsAdmin     bool
	Active      bool
	// Federations は連携している外部のアカウントの提供元（今は "microsoft"）。ID や subject は含めない
	Federations []string
}

// Directory は人の情報を読む。いなければ ErrPersonNotFound。
type Directory interface {
	Person(ctx context.Context, id uuid.UUID) (Person, error)
}
