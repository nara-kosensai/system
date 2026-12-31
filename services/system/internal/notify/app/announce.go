// Package app の一斉配信（SPEC-12 12-FR-30〜34）。お知らせを、対象の人の受信箱に一度に入れる。
// 予約した配信は SendDue（ワーカー）が、期限が来たときに宛先を決め直して送る。
package app

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/notify/domain"
)

// Actor は送る人。IsAdmin は管理者、Staff は年度のスタッフ（役割表に載っている人）。
type Actor struct {
	PersonID uuid.UUID
	IsAdmin  bool
}

// Announcement は一斉配信の記録。SentAt と CanceledAt が空で ScheduledAt があれば、予約のまま。
type Announcement struct {
	ID             uuid.UUID
	FiscalYearID   uuid.UUID
	SentBy         uuid.UUID
	Title          string
	Body           string
	Link           string
	Targets        []domain.Target
	RecipientCount int
	// FileIDs は添付（file_object の ID。順番どおり）。Attachments は一覧・受信箱で返す中身の情報
	FileIDs     []uuid.UUID
	Attachments []Attachment
	CreatedAt   time.Time
	ScheduledAt *time.Time
	SentAt      *time.Time
	CanceledAt  *time.Time
	// ReadCount は既読の数。結ばれた受信箱の項目が一件もなければ nil（古い配信と、まだ送っていないもの）
	ReadCount *int
	// CanManage は取り消しと宛先の表示ができるか（履歴を見た人が送った人か管理者か）
	CanManage bool
}

// 配信の状態（API の status）。
const (
	StatusScheduled = "scheduled"
	StatusSent      = "sent"
	StatusCanceled  = "canceled"
)

// Status は配信の状態を返す。
func (a Announcement) Status() string {
	switch {
	case a.CanceledAt != nil:
		return StatusCanceled
	case a.SentAt != nil:
		return StatusSent
	}
	return StatusScheduled
}

// Standing は送った人の、送るときの確かめ（予約の送信の直前）。
type Standing struct {
	Active  bool // 人が有効か
	IsAdmin bool
}

// Recipient は宛先の一人（12-FR-33）。
type Recipient struct {
	DisplayName    string
	Read           bool
	Participations []string // その年度の参加の名前
}

// ParticipationRef は、配信の対象に選べる参加（終わった・却下を除く）。
type ParticipationRef struct {
	ID               uuid.UUID
	Kind             string
	Name             string
	OrganizationName string
}

// ExtraSchema は年度・種類の追加項目の定義（SPEC-10 10-FR-21）。
type ExtraSchema struct {
	Kind     string
	Schema   json.RawMessage
	UISchema json.RawMessage
}

// AnnounceStore は一斉配信の保存先と、宛先の解決。
type AnnounceStore interface {
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
	// Resolve は対象の人（重複なし・有効な人だけ）を返す
	Resolve(ctx context.Context, fiscalYearID uuid.UUID, targets []domain.Target) ([]uuid.UUID, error)
	// IsStaff は、その人がその年度のスタッフ（役割表に載っている）か
	IsStaff(ctx context.Context, personID, fiscalYearID uuid.UUID) (bool, error)
	// InsertAnnouncement は配信の記録を書く（予約は ScheduledAt、送るときは SentAt を入れる）
	InsertAnnouncement(ctx context.Context, a Announcement) error
	// ListAnnouncements は年度の配信の記録を新しい順に返す（既読の数を含む）
	ListAnnouncements(ctx context.Context, fiscalYearID uuid.UUID, limit int) ([]Announcement, error)
	// Get は配信の記録を一件返す。なければ domain.ErrNotFound
	Get(ctx context.Context, id uuid.UUID) (Announcement, error)
	// CancelScheduled は、まだ送っていない予約を取り消す。取り消せば true
	CancelScheduled(ctx context.Context, id uuid.UUID, at time.Time) (bool, error)
	// Recipients は配信の宛先と既読（未読が先・名前順）
	Recipients(ctx context.Context, id, fiscalYearID uuid.UUID) ([]Recipient, error)
	// TargetParticipations は年度の、対象に選べる参加
	TargetParticipations(ctx context.Context, fiscalYearID uuid.UUID) ([]ParticipationRef, error)
	// ExtraSchemas は年度の追加項目の定義（種類ごと）
	ExtraSchemas(ctx context.Context, fiscalYearID uuid.UUID) ([]ExtraSchema, error)
	// DueIDs は、送る時刻が来ている予約の ID を、古い順に返す
	DueIDs(ctx context.Context, now time.Time, limit int) ([]uuid.UUID, error)
	// LockDue は送る時刻が来ている予約を行ロック付きで取る（ほかで取られていれば ok は false）
	LockDue(ctx context.Context, id uuid.UUID, now time.Time) (Announcement, bool, error)
	// OwnCleanFiles は、owner が上げた・検査を通った・削除されていない・暗号化されていないファイルの数を返す（添付の確かめ）
	OwnCleanFiles(ctx context.Context, owner uuid.UUID, ids []uuid.UUID) (int, error)
	// Standing は人が有効か・管理者かを返す（送る前の確かめ）
	Standing(ctx context.Context, personID uuid.UUID) (Standing, error)
	// MarkSent は送ったことと宛先の数を書く
	MarkSent(ctx context.Context, id uuid.UUID, recipients int, at time.Time) error
	// MarkCanceled は送らずに取り消したことを書く（送る前の確かめで無効になったとき）
	MarkCanceled(ctx context.Context, id uuid.UUID, at time.Time) error
}

// SendInput は配信の入力。DryRun なら件数だけを返し、何も書かない（12-FR-30 の送る前の確認）。
// ScheduledAt があれば予約する（今より後・1年以内。12-FR-32）。宛先は送るときに決め直す。
type SendInput struct {
	FiscalYearID uuid.UUID
	Title        string
	Body         string
	Link         string
	Targets      []domain.Target
	ScheduledAt  *time.Time
	// FileIDs は添付（自分が上げ、検査を通ったもの。最大10件・重複なし。12-FR-36）
	FileIDs []uuid.UUID
	DryRun  bool
}

// MaxScheduleAhead は予約できる最も先の時刻（今から1年）。
const MaxScheduleAhead = 365 * 24 * time.Hour

// Announcements は一斉配信のユースケース。
type Announcements struct {
	Store AnnounceStore
	Inbox *Service
	Now   func() time.Time

	mu       sync.Mutex
	failures map[uuid.UUID]failure
}

// failure は予約の送信が失敗した記録。次に試すまで待つ（同じ失敗を速く繰り返さない）。
type failure struct {
	n    int
	next time.Time
}

// retryBase と retryMax は失敗のあとの待ち時間（倍々に伸びる）。
const (
	retryBase = 30 * time.Second
	retryMax  = time.Hour
)

// Send は対象の人に、お知らせを送る（または予約する）。送った記録の ID（DryRun なら nil）と、対象の人の数を返す。
// 全体（all_staff）は管理者だけ（12-FR-31）。ほかはその年度のスタッフが送れる。
func (a *Announcements) Send(ctx context.Context, actor Actor, in SendInput) (*uuid.UUID, int, error) {
	if err := domain.CheckAnnouncement(in.Title, in.Body); err != nil || len(in.Targets) == 0 {
		return nil, 0, domain.ErrInvalidAnnouncement
	}
	now := a.Now()
	if in.ScheduledAt != nil && (!in.ScheduledAt.After(now) || in.ScheduledAt.After(now.Add(MaxScheduleAhead))) {
		return nil, 0, domain.ErrInvalidAnnouncement
	}
	for _, t := range in.Targets {
		if err := domain.CheckTarget(t); err != nil {
			return nil, 0, err
		}
		if t.Kind == domain.TargetAllStaff && !actor.IsAdmin {
			return nil, 0, domain.ErrAnnouncementNotAllowed
		}
	}
	if !actor.IsAdmin {
		ok, err := a.Store.IsStaff(ctx, actor.PersonID, in.FiscalYearID)
		if err != nil {
			return nil, 0, err
		}
		if !ok {
			return nil, 0, domain.ErrAnnouncementNotAllowed
		}
	}
	// 添付は、DryRun のときも送るときと同じに確かめる（送れない添付を画面で通さない）
	if err := a.checkFiles(ctx, actor.PersonID, in.FileIDs); err != nil {
		return nil, 0, err
	}
	people, err := a.Store.Resolve(ctx, in.FiscalYearID, in.Targets)
	if err != nil {
		return nil, 0, err
	}
	if in.DryRun {
		return nil, len(people), nil
	}
	ann := Announcement{ID: uuid.New(), FiscalYearID: in.FiscalYearID, SentBy: actor.PersonID, Title: in.Title, Body: in.Body,
		Link: in.Link, Targets: in.Targets, RecipientCount: len(people), CreatedAt: now, ScheduledAt: in.ScheduledAt, FileIDs: in.FileIDs}
	sendNow := in.ScheduledAt == nil
	if sendNow {
		ann.SentAt = &now
	}
	err = a.Store.InTx(ctx, func(ctx context.Context) error {
		if err := a.Store.InsertAnnouncement(ctx, ann); err != nil {
			return err
		}
		if !sendNow {
			return nil
		}
		return a.deliver(ctx, ann, people)
	})
	if err != nil {
		return nil, 0, err
	}
	return &ann.ID, len(people), nil
}

// checkFiles は添付を確かめる。10件まで・重複なし・送る人が上げた検査済みのもの（全件）。合わなければ ErrInvalidAttachment。
func (a *Announcements) checkFiles(ctx context.Context, owner uuid.UUID, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	if len(ids) > domain.MaxAttachments {
		return domain.ErrInvalidAttachment
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range ids {
		if seen[id] {
			return domain.ErrInvalidAttachment
		}
		seen[id] = true
	}
	n, err := a.Store.OwnCleanFiles(ctx, owner, ids)
	if err != nil {
		return err
	}
	if n != len(ids) {
		return domain.ErrInvalidAttachment
	}
	return nil
}

// deliver は宛先の受信箱に項目を入れる。配信の ID を項目に結ぶ（既読の集計）。
func (a *Announcements) deliver(ctx context.Context, ann Announcement, people []uuid.UUID) error {
	id := ann.ID
	for _, p := range people {
		if _, err := a.Inbox.Add(ctx, NewItem{PersonID: p, Kind: domain.KindNotice, Title: ann.Title, Body: ann.Body, Link: ann.Link,
			Source: "announcement", AnnouncementID: &id}); err != nil {
			return err
		}
	}
	return nil
}

// Cancel は予約した配信を取り消す（12-FR-32）。予約した人と管理者だけ。ほかの人には、ないものと同じ（ErrNotFound）。
// 送った後の配信は取り消せない（ErrAnnouncementNotScheduled）。
func (a *Announcements) Cancel(ctx context.Context, actor Actor, id uuid.UUID) error {
	ann, err := a.Store.Get(ctx, id)
	if err != nil {
		return err
	}
	if !canManage(actor, ann) {
		return domain.ErrNotFound
	}
	ok, err := a.Store.CancelScheduled(ctx, id, a.Now())
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrAnnouncementNotScheduled
	}
	return nil
}

// Recipients は配信の宛先と既読を返す（12-FR-33）。送った人と管理者だけ。ほかの人には ErrNotFound。
func (a *Announcements) Recipients(ctx context.Context, actor Actor, id uuid.UUID) ([]Recipient, error) {
	ann, err := a.Store.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !canManage(actor, ann) {
		return nil, domain.ErrNotFound
	}
	return a.Store.Recipients(ctx, id, ann.FiscalYearID)
}

// canManage は、送った人か管理者か（取り消し・宛先の表示）。
func canManage(actor Actor, ann Announcement) bool {
	return actor.IsAdmin || ann.SentBy == actor.PersonID
}

// History は年度の配信の記録を返す。スタッフと管理者だけ（12-FR-31）。
func (a *Announcements) History(ctx context.Context, actor Actor, fiscalYearID uuid.UUID) ([]Announcement, error) {
	if err := a.checkStaff(ctx, actor, fiscalYearID); err != nil {
		return nil, err
	}
	list, err := a.Store.ListAnnouncements(ctx, fiscalYearID, 100)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].CanManage = canManage(actor, list[i])
	}
	return list, nil
}

// checkStaff は、管理者かその年度のスタッフかを確かめる。
func (a *Announcements) checkStaff(ctx context.Context, actor Actor, fiscalYearID uuid.UUID) error {
	if actor.IsAdmin {
		return nil
	}
	ok, err := a.Store.IsStaff(ctx, actor.PersonID, fiscalYearID)
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrAnnouncementNotAllowed
	}
	return nil
}

// SendDue は、送る時刻が来た予約を一件ずつ送る（12-FR-32）。送った件数を返す。
// 一件の失敗でほかは止めない。失敗した予約は、待ち時間（倍々に伸びる）のあとでだけ試す。
func (a *Announcements) SendDue(ctx context.Context) (int, error) {
	now := a.Now()
	ids, err := a.Store.DueIDs(ctx, now, 20)
	if err != nil {
		return 0, err
	}
	n := 0
	var first error
	for _, id := range ids {
		if a.waiting(id, now) {
			continue
		}
		sent, err := a.sendOne(ctx, id, now)
		if err != nil {
			a.fail(id, now)
			if first == nil {
				first = err
			}
			continue
		}
		a.succeed(id)
		if sent {
			n++
		}
	}
	return n, first
}

// sendOne は一件の予約を、行ロックの中で送る。送れなければ（送った人が無効・権限がない）取り消す。
// sent は実際に送ったか。
func (a *Announcements) sendOne(ctx context.Context, id uuid.UUID, now time.Time) (bool, error) {
	var sent bool
	err := a.Store.InTx(ctx, func(ctx context.Context) error {
		ann, ok, err := a.Store.LockDue(ctx, id, now)
		if err != nil || !ok {
			return err
		}
		st, err := a.Store.Standing(ctx, ann.SentBy)
		if err != nil {
			return err
		}
		// 送った人が今も有効で、管理者か（全体の対象は管理者だけ）、その年度のスタッフであること
		allowed := st.Active
		if allowed && !st.IsAdmin {
			allowed = !hasAllStaff(ann.Targets)
			if allowed {
				if allowed, err = a.Store.IsStaff(ctx, ann.SentBy, ann.FiscalYearID); err != nil {
					return err
				}
			}
		}
		if !allowed {
			return a.Store.MarkCanceled(ctx, id, now)
		}
		people, err := a.Store.Resolve(ctx, ann.FiscalYearID, ann.Targets)
		if err != nil {
			return err
		}
		if err := a.deliver(ctx, ann, people); err != nil {
			return err
		}
		sent = true
		return a.Store.MarkSent(ctx, id, len(people), now)
	})
	return sent, err
}

// hasAllStaff は、全体（all_staff）の対象があるか。
func hasAllStaff(ts []domain.Target) bool {
	for _, t := range ts {
		if t.Kind == domain.TargetAllStaff {
			return true
		}
	}
	return false
}

// waiting は、この予約が失敗のあとの待ち時間の中か。
func (a *Announcements) waiting(id uuid.UUID, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	f, ok := a.failures[id]
	return ok && now.Before(f.next)
}

// fail は失敗を記録し、次に試すまでの待ち時間を伸ばす。
func (a *Announcements) fail(id uuid.UUID, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.failures == nil {
		a.failures = map[uuid.UUID]failure{}
	}
	f := a.failures[id]
	f.n++
	wait := retryBase << min(f.n-1, 10)
	if wait > retryMax {
		wait = retryMax
	}
	f.next = now.Add(wait)
	a.failures[id] = f
}

// succeed は失敗の記録を消す。
func (a *Announcements) succeed(id uuid.UUID) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.failures, id)
}
