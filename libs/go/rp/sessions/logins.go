package sessions

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/libs/go/rp/principal"
	"github.com/fumikun/hr/libs/go/rp/session"
)

// ErrMicrosoftLinkRace は、同じ Entra のアカウント（tid・oid）の結び付けが、同時の別の行と衝突したとき（一意制約）。
// 呼び出し側は、衝突として扱う（結び付けは一つだけ）。
var ErrMicrosoftLinkRace = errors.New("sessions: microsoft link race")

// ActionMicrosoftLink は、Entra のアカウントを人に結び付けた操作の記録（操作履歴の action）
const ActionMicrosoftLink = "identity.microsoft.link"

// LinkStore は、Entra のアカウントと人の対応の保存（pg が実装する。KOS と POS で共用）。
type LinkStore interface {
	// MicrosoftPerson は (tid, oid) に結び付いた人を返す（無ければ ok が false）。
	MicrosoftPerson(ctx context.Context, tenant, oid uuid.UUID) (person uuid.UUID, ok bool, err error)
	// LockPersonByEmail は、小文字のメールが一致する人を行ロック（FOR UPDATE）して返す。n は一致の数。
	LockPersonByEmail(ctx context.Context, email string) (id uuid.UUID, status string, n int, err error)
	// LockPerson は人の行をロックする（無ければ session.ErrNotFound）。
	LockPerson(ctx context.Context, id uuid.UUID) error
	// CountMicrosoftLinks は人に結び付いた、そのテナントの Entra のアカウントの数を返す。
	CountMicrosoftLinks(ctx context.Context, tenant, person uuid.UUID) (int, error)
	// InsertMicrosoftLink は結び付けを入れる（同じ (tid, oid) が既にあれば ErrMicrosoftLinkRace）。
	InsertMicrosoftLink(ctx context.Context, tenant, oid, person uuid.UUID, now time.Time) error
}

// Logins は principal.Logins の実装（Entra のアカウントと人の対応）。
// 結び付けは、人の行を FOR UPDATE で固定してから、既存の結び付けを数える（同時の初回ログインで二重に結び付かないため）。
type Logins struct {
	Store  LinkStore
	Runner tx.Runner
	Clock  clock.Clock
	Audit  auditport.Recorder
}

var _ principal.Logins = (*Logins)(nil)

// PersonByMicrosoft は (tid, oid) に結び付いた人を返す。
func (l *Logins) PersonByMicrosoft(ctx context.Context, tenant, oid string) (uuid.UUID, bool, error) {
	t, o, err := parseLinkIDs(tenant, oid)
	if err != nil {
		return uuid.Nil, false, err
	}
	return l.Store.MicrosoftPerson(ctx, t, o)
}

// LinkByEmail は、メールが一致する active の人に、そのテナントのアカウントがまだ結び付いていなければ (tid, oid) を結び付ける。
// 前のテナントの結び付きは数えない（oid はテナントごとに違うので、テナントを替えたあとの最初のログインで、同じ人に結び付け直す）。
// 前のテナントの ID トークンは tid の検査で拒否されるので、残った行ではログインできない。
func (l *Logins) LinkByEmail(ctx context.Context, email, tenant, oid string, m principal.Meta) (principal.LinkResult, uuid.UUID, error) {
	t, o, err := parseLinkIDs(tenant, oid)
	if err != nil {
		return principal.LinkNone, uuid.Nil, err
	}
	res := principal.LinkNone
	var person uuid.UUID
	err = l.Runner.Run(ctx, func(ctx context.Context) error {
		id, status, n, err := l.Store.LockPersonByEmail(ctx, email)
		if err != nil {
			return err
		}
		switch {
		case n == 0:
			res = principal.LinkNone
			return nil
		case n > 1:
			// 同じメールの人が二人以上は、どちらか決められないので結び付けない
			res = principal.LinkConflict
			return nil
		case status != string(session.StatusActive):
			// 停止・招待などの人は入れない（ログインの拒否として扱う）
			res = principal.LinkInactive
			return nil
		}
		linked, err := l.Store.CountMicrosoftLinks(ctx, t, id)
		if err != nil {
			return err
		}
		if linked > 0 {
			// 同じテナントの別のアカウントが既に結び付いている（同じ人に二つは結び付けない）
			res = principal.LinkConflict
			return nil
		}
		if err := l.insert(ctx, t, o, id, m); err != nil {
			return err
		}
		res, person = principal.LinkDone, id
		return nil
	})
	if errors.Is(err, ErrMicrosoftLinkRace) {
		return principal.LinkConflict, uuid.Nil, nil
	}
	if err != nil {
		return principal.LinkNone, uuid.Nil, err
	}
	return res, person, nil
}

// Link は人に (tid, oid) を結び付ける（招待で作った人）。衝突は principal.ErrLinkConflict。
func (l *Logins) Link(ctx context.Context, person uuid.UUID, tenant, oid string, m principal.Meta) error {
	t, o, err := parseLinkIDs(tenant, oid)
	if err != nil {
		return err
	}
	return l.Runner.Run(ctx, func(ctx context.Context) error {
		if err := l.Store.LockPerson(ctx, person); err != nil {
			return err
		}
		if err := l.insert(ctx, t, o, person, m); err != nil {
			if errors.Is(err, ErrMicrosoftLinkRace) {
				return principal.ErrLinkConflict
			}
			return err
		}
		return nil
	})
}

// insert は結び付けを入れ、操作履歴に残す（tid は残し、email と oid は残さない）。
func (l *Logins) insert(ctx context.Context, tenant, oid, person uuid.UUID, m principal.Meta) error {
	now := l.now()
	if err := l.Store.InsertMicrosoftLink(ctx, tenant, oid, person, now); err != nil {
		return err
	}
	return l.audit(ctx, m, person, tenant)
}

func (l *Logins) now() time.Time {
	if l.Clock != nil {
		return l.Clock.Now()
	}
	return time.Now()
}

func (l *Logins) audit(ctx context.Context, m principal.Meta, person, tenant uuid.UUID) error {
	if l.Audit == nil {
		return nil
	}
	return l.Audit.Record(ctx, auditport.Event{Action: ActionMicrosoftLink, ResourceKind: "person", ResourceID: person.String(),
		Result: "success", RequestID: m.RequestID, IP: m.IP, Changes: map[string]any{"tenant": tenant.String()}})
}

func parseLinkIDs(tenant, oid string) (uuid.UUID, uuid.UUID, error) {
	t, err := uuid.Parse(tenant)
	if err != nil {
		return uuid.Nil, uuid.Nil, fmt.Errorf("sessions: tenant is not a GUID")
	}
	o, err := uuid.Parse(oid)
	if err != nil {
		return uuid.Nil, uuid.Nil, fmt.Errorf("sessions: oid is not a GUID")
	}
	return t, o, nil
}
