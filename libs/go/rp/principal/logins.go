package principal

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// ErrLinkConflict は、Entra のアカウント（tid・oid）の結び付けが、既にある結び付けと衝突したとき
// （同じ oid が別の人に結び付いている・人に別の oid が結び付いている・同時の登録の競合）。
var ErrLinkConflict = errors.New("principal: microsoft link conflict")

// LinkResult は、メールで人を探して Entra のアカウントを結び付けた結果。
type LinkResult int

const (
	// LinkNone は、メールが一致する人がいないこと（結び付けはしない）
	LinkNone LinkResult = iota
	// LinkDone は、人に結び付けたこと
	LinkDone
	// LinkInactive は、メールが一致する人が active でないこと（結び付けはしない）
	LinkInactive
	// LinkConflict は、一致する人に、同じテナントの別の Entra のアカウントが既に結び付いていること（結び付けはしない）
	LinkConflict
)

// Logins は、Entra のアカウント（tid・oid）と人の対応（person_microsoft）。KOS と POS が使う。
// 人の引き当ては、(tid, oid) → 人 → 無ければメールの一致（active で、まだ結び付いていない人）の順。
type Logins interface {
	// PersonByMicrosoft は (tid, oid) に結び付いた人を返す（無ければ ok が false）。
	PersonByMicrosoft(ctx context.Context, tenant, oid string) (person uuid.UUID, ok bool, err error)
	// LinkByEmail は、メールが一致する人に (tid, oid) を結び付ける（操作履歴に残す）。
	LinkByEmail(ctx context.Context, email, tenant, oid string, m Meta) (LinkResult, uuid.UUID, error)
	// Link は人に (tid, oid) を結び付ける（招待で作った人。同じ oid が既にあれば ErrLinkConflict）。
	Link(ctx context.Context, person uuid.UUID, tenant, oid string, m Meta) error
}
