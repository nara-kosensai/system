package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/notify/domain"
)

type memInbox struct {
	items    []Item
	queued   []uuid.UUID
	channels []string
	prefs    Prefs
	prefsSet bool
}

func (m *memInbox) Queue(_ context.Context, id uuid.UUID, ch string, _ time.Time) error {
	m.queued = append(m.queued, id)
	m.channels = append(m.channels, ch)
	return nil
}

func (m *memInbox) SaveSubscription(context.Context, uuid.UUID, Subscription, time.Time) error {
	return nil
}

func (m *memInbox) RemoveSubscription(context.Context, uuid.UUID, string) error { return nil }

func (m *memInbox) Prefs(context.Context, uuid.UUID) (Prefs, error) {
	if !m.prefsSet {
		return DefaultPrefs, nil
	}
	return m.prefs, nil
}

func (m *memInbox) SetPrefs(context.Context, uuid.UUID, Prefs) error { return nil }

func (m *memInbox) InsertItem(_ context.Context, it Item) error {
	m.items = append(m.items, it)
	return nil
}

func (m *memInbox) ListItems(_ context.Context, p uuid.UUID, f Filter) ([]Item, error) {
	var out []Item
	for _, it := range m.items {
		if it.PersonID != p || (f.Kind != "" && it.Kind != f.Kind) || (f.UnreadOnly && it.ReadAt != nil) {
			continue
		}
		out = append(out, it)
	}
	return out, nil
}

func (m *memInbox) MarkItemRead(_ context.Context, p, id uuid.UUID, at time.Time) error {
	for i := range m.items {
		if m.items[i].ID == id && m.items[i].PersonID == p {
			m.items[i].ReadAt = &at
			return nil
		}
	}
	return domain.ErrNotFound
}

func (m *memInbox) CompleteItem(_ context.Context, id uuid.UUID, at time.Time) error {
	for i := range m.items {
		if m.items[i].ID == id {
			m.items[i].DoneAt = &at
		}
	}
	return nil
}

func (m *memInbox) CountItems(_ context.Context, p uuid.UUID) (Counts, error) {
	var c Counts
	for _, it := range m.items {
		if it.PersonID != p {
			continue
		}
		if it.ReadAt == nil {
			c.Unread++
		}
		if it.Open() {
			c.OpenTodos++
		}
	}
	return c, nil
}

// 受信箱（12-FR-01・04・05）: やること（完了で閉じる）、既読は本人の項目だけ、数。
func TestInboxTodosCloseAndReadIsPerPerson(t *testing.T) {
	ctx := context.Background()
	st := &memInbox{}
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	svc := &Service{Store: st, Now: func() time.Time { return now }}
	me, other := uuid.New(), uuid.New()

	todo, err := svc.Add(ctx, NewItem{PersonID: me, Kind: domain.KindTodo, Title: "誓約書を出してください", Source: "documents"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Add(ctx, NewItem{PersonID: me, Kind: domain.KindNotice, Title: "会期のお知らせ", Source: "admin"}); err != nil {
		t.Fatal(err)
	}
	if c, _ := svc.Count(ctx, me); c.Unread != 2 || c.OpenTodos != 1 {
		t.Fatalf("数: %+v", c)
	}
	if err := svc.MarkRead(ctx, other, todo); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("ほかの人の項目を既読にできた: %v", err)
	}
	if err := svc.MarkRead(ctx, me, todo); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.List(ctx, me, Filter{UnreadOnly: true}); len(got) != 1 {
		t.Fatalf("未読の絞り込み: %d", len(got))
	}
	if err := svc.Complete(ctx, todo); err != nil {
		t.Fatal(err)
	}
	if c, _ := svc.Count(ctx, me); c.OpenTodos != 0 {
		t.Fatalf("完了したのに残った: %+v", c)
	}
	if got, _ := svc.List(ctx, me, Filter{Kind: domain.KindNotice}); len(got) != 1 {
		t.Fatalf("お知らせの絞り込み: %d", len(got))
	}
	if _, err := svc.Add(ctx, NewItem{PersonID: me, Kind: "alert", Title: "x", Source: "x"}); !errors.Is(err, domain.ErrInvalidItem) {
		t.Fatalf("不正な項目を通した: %v", err)
	}
}
