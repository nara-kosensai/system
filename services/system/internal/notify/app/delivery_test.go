package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type fakeMail struct {
	fail    bool
	sent    []string
	subject []string
	bodies  []string
}

func (f *fakeMail) Send(_ context.Context, to, subject, body string) error {
	if f.fail {
		return errors.New("smtp down")
	}
	f.sent = append(f.sent, to)
	f.subject = append(f.subject, subject)
	f.bodies = append(f.bodies, body)
	return nil
}

// memDelivery は DeliveryStore の試験用実装（一件だけ持つ）。
type memDelivery struct {
	p          Pending
	status     string
	next       time.Time
	attempts   int
	lastErr    string
	lockedOnce bool
	subs       []Subscription
	deleted    []uuid.UUID
	siblings   []Pending
	marks      []string
}

func (m *memDelivery) Siblings(_ context.Context, _ Pending, _ time.Time) ([]Pending, error) {
	return m.siblings, nil
}

func (m *memDelivery) Subscriptions(context.Context, uuid.UUID) ([]Subscription, error) {
	return m.subs, nil
}

func (m *memDelivery) DeleteSubscription(_ context.Context, id uuid.UUID) error {
	m.deleted = append(m.deleted, id)
	return nil
}

type fakePush struct {
	gone map[string]bool
	sent []string
}

func (f *fakePush) Push(_ context.Context, sub Subscription, _ []byte) error {
	if f.gone[sub.Endpoint] {
		return ErrPushGone
	}
	f.sent = append(f.sent, sub.Endpoint)
	return nil
}

func (m *memDelivery) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

func (m *memDelivery) DueIDs(_ context.Context, now time.Time, _ int) ([]uuid.UUID, error) {
	if m.status == "pending" && !m.next.After(now) {
		return []uuid.UUID{m.p.ID}, nil
	}
	return nil, nil
}

func (m *memDelivery) Lock(_ context.Context, id uuid.UUID, now time.Time) (Pending, bool, error) {
	if m.status != "pending" || m.next.After(now) || id != m.p.ID {
		return Pending{}, false, nil
	}
	m.p.Attempts = m.attempts
	return m.p, true, nil
}

func (m *memDelivery) Mark(_ context.Context, _ uuid.UUID, status string, attempts int, next time.Time, lastErr string, _ time.Time) error {
	m.status, m.attempts, m.next, m.lastErr = status, attempts, next, lastErr
	m.marks = append(m.marks, status)
	return nil
}

func TestDeliverSendsOnceAndMarksSent(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	st := &memDelivery{p: Pending{ID: uuid.New(), Channel: ChannelEmail, Email: "p@example.test", Title: "件名"}, status: "pending", next: now}
	mail := &fakeMail{}
	s := &Sender{Store: st, Mail: mail, Now: func() time.Time { return now }}
	n, err := s.DeliverDue(context.Background(), 10)
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if st.status != "sent" || len(mail.sent) != 1 {
		t.Fatalf("status=%s sent=%v", st.status, mail.sent)
	}
	if n, _ := s.DeliverDue(context.Background(), 10); n != 0 {
		t.Fatal("a sent mail must not be sent again")
	}
}

func TestDeliverBacksOffThenGivesUp(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	st := &memDelivery{p: Pending{ID: uuid.New(), Channel: ChannelEmail, Email: "p@example.test", Title: "件名"}, status: "pending", next: now}
	s := &Sender{Store: st, Mail: &fakeMail{fail: true}, Now: func() time.Time { return now }}
	if _, err := s.DeliverDue(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	if st.status != "pending" || st.attempts != 1 || !st.next.Equal(now.Add(time.Minute)) {
		t.Fatalf("after 1 failure: status=%s attempts=%d next=%v", st.status, st.attempts, st.next)
	}
	st.next = now
	st.attempts = MaxDeliveryAttempts - 1
	if _, err := s.DeliverDue(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	if st.status != "failed" {
		t.Fatalf("after the last attempt: status=%s", st.status)
	}
}

func TestMailBodyHasTitleAndLinkOnly(t *testing.T) {
	b := mailBody(Pending{Title: "審査の依頼", Link: "/requirements/1", Email: "secret@example.test"})
	if strings.Contains(b, "secret@example.test") {
		t.Fatal("the body must not contain the address")
	}
	if !strings.Contains(b, "審査の依頼") || !strings.Contains(b, "/requirements/1") {
		t.Fatalf("body: %q", b)
	}
}

func TestPushGoneSubscriptionIsRemovedAndOthersStillGetIt(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	dead := Subscription{ID: uuid.New(), Endpoint: "https://fcm.googleapis.com/dead"}
	live := Subscription{ID: uuid.New(), Endpoint: "https://fcm.googleapis.com/live"}
	st := &memDelivery{p: Pending{ID: uuid.New(), Channel: ChannelPush, Title: "件名"}, status: "pending", next: now, subs: []Subscription{dead, live}}
	push := &fakePush{gone: map[string]bool{dead.Endpoint: true}}
	s := &Sender{Store: st, Mail: &fakeMail{}, Push: push, Now: func() time.Time { return now }}
	if _, err := s.DeliverDue(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	if st.status != "sent" || len(push.sent) != 1 || push.sent[0] != live.Endpoint {
		t.Fatalf("status=%s sent=%v", st.status, push.sent)
	}
	if len(st.deleted) != 1 || st.deleted[0] != dead.ID {
		t.Fatalf("deleted=%v", st.deleted)
	}
}

func TestPushWithoutVAPIDKeyFailsAndRetries(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	st := &memDelivery{p: Pending{ID: uuid.New(), Channel: ChannelPush, Title: "件名"}, status: "pending", next: now}
	s := &Sender{Store: st, Mail: &fakeMail{}, Push: nil, Now: func() time.Time { return now }}
	if _, err := s.DeliverDue(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	if st.status != "pending" || st.attempts != 1 || st.lastErr == "" {
		t.Fatalf("status=%s attempts=%d err=%q", st.status, st.attempts, st.lastErr)
	}
}

// 夜間（22時〜7時、日本時間）は朝の7時まで待つ（12-FR-15）。
func TestQuietHoursDefersToMorning(t *testing.T) {
	night := time.Date(2026, 12, 18, 14, 30, 0, 0, time.UTC) // 23:30 JST
	until, ok := quietUntil(night)
	if !ok || !until.Equal(time.Date(2026, 12, 19, 7, 0, 0, 0, jst)) {
		t.Fatalf("until=%v ok=%v", until, ok)
	}
	early := time.Date(2026, 12, 18, 21, 30, 0, 0, time.UTC) // 06:30 JST
	if until, ok := quietUntil(early); !ok || !until.Equal(time.Date(2026, 12, 19, 7, 0, 0, 0, jst)) {
		t.Fatalf("early until=%v ok=%v", until, ok)
	}
	day := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC) // 19:00 JST
	if _, ok := quietUntil(day); ok {
		t.Fatal("19:00 is not quiet")
	}
}

func TestQuietHoursSkipsNormalButNotUrgent(t *testing.T) {
	night := time.Date(2026, 12, 18, 14, 30, 0, 0, time.UTC)
	st := &memDelivery{p: Pending{ID: uuid.New(), Channel: ChannelEmail, Title: "件名"}, status: "pending", next: night}
	mail := &fakeMail{}
	s := &Sender{Store: st, Mail: mail, Now: func() time.Time { return night }}
	if _, err := s.DeliverDue(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	if len(mail.sent) != 0 || st.status != "pending" || !st.next.After(night) {
		t.Fatalf("normal item must wait: sent=%v status=%s next=%v", mail.sent, st.status, st.next)
	}
	st2 := &memDelivery{p: Pending{ID: uuid.New(), Channel: ChannelEmail, Title: "緊急", Priority: 1}, status: "pending", next: night}
	mail2 := &fakeMail{}
	s2 := &Sender{Store: st2, Mail: mail2, Now: func() time.Time { return night }}
	if _, err := s2.DeliverDue(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	if len(mail2.sent) != 1 {
		t.Fatal("urgent item must be sent at night")
	}
}

// 経路を止めた人には、その経路で送らない。大事な項目はメールを止められない（12-FR-10）。
func TestPrefsSkipChannelsExceptUrgentEmail(t *testing.T) {
	store := &memInbox{prefs: Prefs{Email: false, Push: false}, prefsSet: true}
	svc := &Service{Store: store, Now: func() time.Time { return time.Unix(0, 0) }}
	if _, err := svc.Add(context.Background(), NewItem{PersonID: uuid.New(), Kind: "notice", Title: "通常", Source: "x"}); err != nil {
		t.Fatal(err)
	}
	if len(store.channels) != 0 {
		t.Fatalf("normal item with both off: %v", store.channels)
	}
	if _, err := svc.Add(context.Background(), NewItem{PersonID: uuid.New(), Kind: "notice", Title: "大事", Source: "x", Priority: 1}); err != nil {
		t.Fatal(err)
	}
	if len(store.channels) != 1 || store.channels[0] != ChannelEmail {
		t.Fatalf("urgent item must still go by email: %v", store.channels)
	}
}

// 同じ人・同じ出どころの通知は、1通にまとめる（12-FR-14）。
func TestDigestCombinesSiblingMails(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	sib := Pending{ID: uuid.New(), Channel: ChannelEmail, Title: "二つ目"}
	st := &memDelivery{p: Pending{ID: uuid.New(), Channel: ChannelEmail, Email: "p@example.test", Title: "一つ目", Source: "documents"},
		status: "pending", next: now, siblings: []Pending{sib}}
	mail := &fakeMail{}
	s := &Sender{Store: st, Mail: mail, Now: func() time.Time { return now }}
	if _, err := s.DeliverDue(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	if len(mail.sent) != 1 {
		t.Fatalf("want one combined mail, got %d", len(mail.sent))
	}
	if !strings.Contains(mail.bodies[0], "一つ目") || !strings.Contains(mail.bodies[0], "二つ目") {
		t.Fatalf("body lacks a title: %q", mail.bodies[0])
	}
	if mail.subject[0] != "[お知らせ] 一つ目 ほか 1 件" {
		t.Fatalf("subject: %q", mail.subject[0])
	}
	if len(st.marks) != 2 || st.marks[0] != "sent" || st.marks[1] != "sent" {
		t.Fatalf("each item in the digest must be marked sent: %v", st.marks)
	}
}
