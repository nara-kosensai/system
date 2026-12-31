package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/notify/domain"
)

// 予約（12-FR-32）: 今より後・1年以内だけ。予約は受信箱に入れず、送るときに宛先を決め直す。
func TestScheduleSendDueAndCancel(t *testing.T) {
	admin, a, b := uuid.New(), uuid.New(), uuid.New()
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, domain.JST)
	clock := now
	store := &memAnnounce{people: []uuid.UUID{a, b}, staff: map[uuid.UUID]bool{}, standing: map[uuid.UUID]Standing{admin: {Active: true, IsAdmin: true}}}
	inbox := &memInbox{}
	svc := &Announcements{Store: store, Inbox: &Service{Store: inbox, Now: func() time.Time { return clock }}, Now: func() time.Time { return clock }}
	ctx := context.Background()
	fy := uuid.New()
	targets := []domain.Target{{Kind: domain.TargetParticipationKind, ParticipationKind: "shop"}}
	actor := Actor{PersonID: admin, IsAdmin: true}

	past := now.Add(-time.Minute)
	far := now.Add(MaxScheduleAhead + time.Minute)
	for _, at := range []time.Time{past, now, far} {
		at := at
		if _, _, err := svc.Send(ctx, actor, SendInput{FiscalYearID: fy, Title: "x", Targets: targets, ScheduledAt: &at}); !errors.Is(err, domain.ErrInvalidAnnouncement) {
			t.Fatalf("schedule at %v: err = %v, want invalid", at, err)
		}
	}

	later := now.Add(time.Hour)
	id, n, err := svc.Send(ctx, actor, SendInput{FiscalYearID: fy, Title: "予約", Targets: targets, ScheduledAt: &later})
	if err != nil || id == nil || n != 2 {
		t.Fatalf("schedule: id=%v n=%d err=%v", id, n, err)
	}
	if len(inbox.items) != 0 {
		t.Fatalf("scheduled send wrote %d inbox items before due", len(inbox.items))
	}
	if got := store.byID[*id]; got.SentAt != nil || got.ScheduledAt == nil || got.RecipientCount != 2 {
		t.Fatalf("scheduled row = %+v", got)
	}

	// まだ時刻が来ていなければ送らない
	if n, err := svc.SendDue(ctx); err != nil || n != 0 || len(inbox.items) != 0 {
		t.Fatalf("send due early: n=%d err=%v items=%d", n, err, len(inbox.items))
	}
	// 時刻が来たら一度だけ送る。受信箱の項目は配信の ID に結ばれる
	clock = later
	if n, err := svc.SendDue(ctx); err != nil || n != 1 || len(inbox.items) != 2 {
		t.Fatalf("send due: n=%d err=%v items=%d", n, err, len(inbox.items))
	}
	if inbox.items[0].AnnouncementID == nil || *inbox.items[0].AnnouncementID != *id {
		t.Fatalf("item not linked to announcement: %+v", inbox.items[0].AnnouncementID)
	}
	if n, _ := svc.SendDue(ctx); n != 0 || len(inbox.items) != 2 {
		t.Fatalf("second send due: n=%d items=%d, want no double send", n, len(inbox.items))
	}
	// 送った後は取り消せない
	if err := svc.Cancel(ctx, actor, *id); !errors.Is(err, domain.ErrAnnouncementNotScheduled) {
		t.Fatalf("cancel sent: err = %v, want not scheduled", err)
	}

	// 予約の取り消し: 予約した人以外は見えない（ErrNotFound）。予約した人は取り消せ、二度目は not scheduled
	other := uuid.New()
	later2 := clock.Add(time.Hour)
	id2, _, err := svc.Send(ctx, actor, SendInput{FiscalYearID: fy, Title: "予約2", Targets: targets, ScheduledAt: &later2})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Cancel(ctx, Actor{PersonID: other}, *id2); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("cancel by other: err = %v, want not found", err)
	}
	if err := svc.Cancel(ctx, actor, uuid.New()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("cancel missing: err = %v, want not found", err)
	}
	if err := svc.Cancel(ctx, actor, *id2); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if err := svc.Cancel(ctx, actor, *id2); !errors.Is(err, domain.ErrAnnouncementNotScheduled) {
		t.Fatalf("cancel twice: err = %v", err)
	}
	clock = later2
	if n, _ := svc.SendDue(ctx); n != 0 || len(inbox.items) != 2 {
		t.Fatalf("canceled schedule was sent: n=%d items=%d", n, len(inbox.items))
	}
}

// 送る前の確かめ: 送った人が無効になったら、送らずに取り消す。全体の対象は、スタッフでも管理者でなければ送らない。
func TestSendDueRechecksSender(t *testing.T) {
	staff, inactive := uuid.New(), uuid.New()
	fy := uuid.New()
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, domain.JST)
	store := &memAnnounce{people: []uuid.UUID{uuid.New()}, staff: map[uuid.UUID]bool{staff: true, inactive: true},
		standing: map[uuid.UUID]Standing{staff: {Active: true}, inactive: {Active: false}}}
	inbox := &memInbox{}
	svc := &Announcements{Store: store, Inbox: &Service{Store: inbox, Now: func() time.Time { return now }}, Now: func() time.Time { return now }}
	ctx := context.Background()
	due := now.Add(-time.Minute)
	mk := func(sender uuid.UUID, kind string) uuid.UUID {
		id := uuid.New()
		store.byID = map[uuid.UUID]*Announcement{}
		store.byID[id] = &Announcement{ID: id, FiscalYearID: fy, SentBy: sender, Title: "t", ScheduledAt: &due, RecipientCount: 0,
			Targets: []domain.Target{{Kind: kind, ParticipationKind: "shop"}}}
		store.saved = []Announcement{*store.byID[id]}
		return id
	}
	// 無効な人の予約は取り消す
	id := mk(inactive, domain.TargetParticipationKind)
	if n, err := svc.SendDue(ctx); err != nil || n != 0 || store.byID[id].CanceledAt == nil || len(inbox.items) != 0 {
		t.Fatalf("inactive sender: n=%d err=%v canceled=%v items=%d", n, err, store.byID[id].CanceledAt, len(inbox.items))
	}
	// スタッフが全体の対象を予約していたら（管理者ではないので）取り消す
	id = mk(staff, domain.TargetAllStaff)
	if n, _ := svc.SendDue(ctx); n != 0 || store.byID[id].CanceledAt == nil {
		t.Fatalf("staff all-staff: n=%d canceled=%v, want canceled", n, store.byID[id].CanceledAt)
	}
	// 年度のスタッフが、全体でない対象を予約していれば送る
	id = mk(staff, domain.TargetParticipationKind)
	if n, _ := svc.SendDue(ctx); n != 1 || store.byID[id].SentAt == nil {
		t.Fatalf("staff: n=%d sent=%v, want sent", n, store.byID[id].SentAt)
	}
}

// 一件の失敗でほかは止まらず、失敗したものは待ち時間の中では試さない（同じ失敗を速く繰り返さない）。
func TestSendDueFailureDoesNotStopOthers(t *testing.T) {
	admin := uuid.New()
	fy := uuid.New()
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, domain.JST)
	clock := now
	bad, good := uuid.New(), uuid.New()
	due := now.Add(-time.Minute)
	store := &memAnnounce{people: []uuid.UUID{uuid.New()}, standing: map[uuid.UUID]Standing{admin: {Active: true, IsAdmin: true}},
		failLock: map[uuid.UUID]bool{bad: true}, byID: map[uuid.UUID]*Announcement{}}
	for _, id := range []uuid.UUID{bad, good} {
		store.byID[id] = &Announcement{ID: id, FiscalYearID: fy, SentBy: admin, Title: "t", ScheduledAt: &due,
			Targets: []domain.Target{{Kind: domain.TargetParticipationKind, ParticipationKind: "shop"}}}
		store.saved = append(store.saved, *store.byID[id])
	}
	inbox := &memInbox{}
	svc := &Announcements{Store: store, Inbox: &Service{Store: inbox, Now: func() time.Time { return clock }}, Now: func() time.Time { return clock }}
	ctx := context.Background()

	n, err := svc.SendDue(ctx)
	if err == nil || n != 1 || store.byID[good].SentAt == nil {
		t.Fatalf("first run: n=%d err=%v sent=%v, want one sent and an error", n, err, store.byID[good].SentAt)
	}
	before := store.locks
	if _, err := svc.SendDue(ctx); err != nil || store.locks != before {
		// 失敗した予約は待つので、この回は good（送り済みで対象外）も含め bad を取りに行かない
		t.Fatalf("second run: err=%v locks=%d (before %d), want bad skipped", err, store.locks, before)
	}
	clock = clock.Add(2 * retryBase)
	if _, err := svc.SendDue(ctx); err == nil {
		t.Fatal("after the wait the failing announcement should be tried again")
	}
}
