package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/notify/domain"
)

type memAnnounce struct {
	people   []uuid.UUID
	staff    map[uuid.UUID]bool
	saved    []Announcement
	byID     map[uuid.UUID]*Announcement
	standing map[uuid.UUID]Standing
	files    map[uuid.UUID]uuid.UUID // 添付（ファイルの ID → 持ち主）。OwnCleanFiles が数える
	failLock map[uuid.UUID]bool      // LockDue が失敗する予約
	locks    int                     // LockDue の呼び出し数
	now      *time.Time
}

func (m *memAnnounce) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}
func (m *memAnnounce) Resolve(context.Context, uuid.UUID, []domain.Target) ([]uuid.UUID, error) {
	return m.people, nil
}
func (m *memAnnounce) IsStaff(_ context.Context, p, _ uuid.UUID) (bool, error) {
	return m.staff[p], nil
}
func (m *memAnnounce) InsertAnnouncement(_ context.Context, a Announcement) error {
	m.saved = append(m.saved, a)
	if m.byID == nil {
		m.byID = map[uuid.UUID]*Announcement{}
	}
	cp := a
	m.byID[a.ID] = &cp
	return nil
}
func (m *memAnnounce) OwnCleanFiles(_ context.Context, owner uuid.UUID, ids []uuid.UUID) (int, error) {
	n := 0
	for _, id := range ids {
		if m.files[id] == owner {
			n++
		}
	}
	return n, nil
}
func (m *memAnnounce) ListAnnouncements(context.Context, uuid.UUID, int) ([]Announcement, error) {
	return m.saved, nil
}
func (m *memAnnounce) Get(_ context.Context, id uuid.UUID) (Announcement, error) {
	a, ok := m.byID[id]
	if !ok {
		return Announcement{}, domain.ErrNotFound
	}
	return *a, nil
}
func (m *memAnnounce) CancelScheduled(_ context.Context, id uuid.UUID, at time.Time) (bool, error) {
	a, ok := m.byID[id]
	if !ok || a.ScheduledAt == nil || a.SentAt != nil || a.CanceledAt != nil {
		return false, nil
	}
	a.CanceledAt = &at
	return true, nil
}
func (m *memAnnounce) Recipients(context.Context, uuid.UUID, uuid.UUID) ([]Recipient, error) {
	return nil, nil
}
func (m *memAnnounce) TargetParticipations(context.Context, uuid.UUID) ([]ParticipationRef, error) {
	return nil, nil
}
func (m *memAnnounce) ExtraSchemas(context.Context, uuid.UUID) ([]ExtraSchema, error) {
	return nil, nil
}
func (m *memAnnounce) due(id uuid.UUID, now time.Time) bool {
	a, ok := m.byID[id]
	return ok && a.ScheduledAt != nil && !a.ScheduledAt.After(now) && a.SentAt == nil && a.CanceledAt == nil
}
func (m *memAnnounce) DueIDs(_ context.Context, now time.Time, _ int) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, a := range m.saved {
		if m.due(a.ID, now) {
			out = append(out, a.ID)
		}
	}
	return out, nil
}
func (m *memAnnounce) LockDue(_ context.Context, id uuid.UUID, now time.Time) (Announcement, bool, error) {
	m.locks++
	if m.failLock[id] {
		return Announcement{}, false, errors.New("db down")
	}
	if !m.due(id, now) {
		return Announcement{}, false, nil
	}
	return *m.byID[id], true, nil
}
func (m *memAnnounce) Standing(_ context.Context, p uuid.UUID) (Standing, error) {
	return m.standing[p], nil
}
func (m *memAnnounce) MarkSent(_ context.Context, id uuid.UUID, n int, at time.Time) error {
	a := m.byID[id]
	a.SentAt, a.RecipientCount = &at, n
	return nil
}
func (m *memAnnounce) MarkCanceled(_ context.Context, id uuid.UUID, at time.Time) error {
	m.byID[id].CanceledAt = &at
	return nil
}

// 一斉配信（12-FR-30・31）: 全体は管理者だけ。ほかはスタッフ。確認（dryRun）は何も書かない。
func TestAnnouncementsPermissionsAndDryRun(t *testing.T) {
	staff, admin, a, b := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	store := &memAnnounce{people: []uuid.UUID{a, b}, staff: map[uuid.UUID]bool{staff: true}}
	inbox := &memInbox{}
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, domain.JST)
	svc := &Announcements{Store: store, Inbox: &Service{Store: inbox, Now: func() time.Time { return now }}, Now: func() time.Time { return now }}
	ctx := context.Background()
	fy := uuid.New()
	in := SendInput{FiscalYearID: fy, Title: "明日の集合", Targets: []domain.Target{{Kind: domain.TargetAllStaff}}}

	if _, _, err := svc.Send(ctx, Actor{PersonID: staff, IsAdmin: false}, in); err != domain.ErrAnnouncementNotAllowed {
		t.Fatalf("staff sending to all staff: err = %v, want not allowed", err)
	}
	if _, _, err := svc.Send(ctx, Actor{PersonID: uuid.New()}, SendInput{FiscalYearID: fy, Title: "x", Targets: []domain.Target{{Kind: domain.TargetParticipationKind, ParticipationKind: "shop"}}}); err != domain.ErrAnnouncementNotAllowed {
		t.Fatalf("non-staff: err = %v, want not allowed", err)
	}
	id, n, err := svc.Send(ctx, Actor{PersonID: admin, IsAdmin: true}, SendInput{FiscalYearID: fy, Title: "明日の集合", Targets: in.Targets, DryRun: true})
	if err != nil || id != nil || n != 2 || len(store.saved) != 0 || len(inbox.items) != 0 {
		t.Fatalf("dry run: id=%v n=%d err=%v saved=%d items=%d", id, n, err, len(store.saved), len(inbox.items))
	}
	id, n, err = svc.Send(ctx, Actor{PersonID: admin, IsAdmin: true}, in)
	if err != nil || id == nil || n != 2 {
		t.Fatalf("send: id=%v n=%d err=%v", id, n, err)
	}
	if len(store.saved) != 1 || len(inbox.items) != 2 || inbox.items[0].Source != "announcement" {
		t.Fatalf("saved=%d items=%d", len(store.saved), len(inbox.items))
	}
	if _, _, err := svc.Send(ctx, Actor{PersonID: admin, IsAdmin: true}, SendInput{FiscalYearID: fy, Title: "x"}); err != domain.ErrInvalidAnnouncement {
		t.Errorf("no targets: err = %v", err)
	}
}
