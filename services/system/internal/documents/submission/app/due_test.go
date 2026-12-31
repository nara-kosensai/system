package app

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// dueEvents は締切の変更のイベントだけを数える。
type dueEvents struct {
	recorder
	due []DueChanged
}

func (d *dueEvents) Publish(ctx context.Context, topic string, id uuid.UUID, payload any) error {
	if ev, ok := payload.(DueChanged); ok && topic == TopicDueChanged {
		d.due = append(d.due, ev)
		return nil
	}
	return d.recorder.Publish(ctx, topic, id, payload)
}

// 11-FR-87: 延ばした参加だけが元の締切の後も出せて、遅延にならない。延ばした締切を過ぎたら、もとの扱いに戻る。
func TestExtendedDueAllowsSubmit(t *testing.T) {
	ctx := context.Background()
	rules := baseRules()
	f := setup(t, rules)
	due := f.now.Add(-time.Hour)
	f.store.rules.DueAt = &due
	ev := &dueEvents{}
	f.svc.Events = ev
	s, err := f.svc.SaveDraft(ctx, f.actor, f.sub, 1, json.RawMessage(`{"name":"模擬店"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Submit(ctx, f.actor, f.sub, s.Version); !errors.Is(err, domain.ErrLate) {
		t.Fatalf("延ばす前: %v", err)
	}
	other, err := f.svc.Create(ctx, uuid.New(), rules.RequirementID, nil)
	if err != nil {
		t.Fatal(err)
	}
	ext := f.now.Add(24 * time.Hour)
	extend := func(at time.Time, ids ...uuid.UUID) error {
		return f.svc.ExtendDue(ctx, f.actor, rules.RequirementID, ids, at, "病欠")
	}
	for name, err := range map[string]error{
		"元の締切より前": extend(due.Add(-time.Minute), s.ParticipationID),
		"今より前":    extend(f.now.Add(-time.Minute), s.ParticipationID),
		"対象でない団体": extend(ext, uuid.New()),
		"団体なし":    extend(ext),
	} {
		if !errors.Is(err, ErrDueExtension) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// 同じ団体の重複は一件。同じ締切での置き換えは知らせない
	for range 2 {
		if err := extend(ext, s.ParticipationID, s.ParticipationID); err != nil {
			t.Fatal(err)
		}
	}
	if len(ev.due) != 1 || !ev.due[0].DueAt.Equal(ext) || ev.due[0].ParticipationID != s.ParticipationID {
		t.Fatalf("イベント: %+v", ev.due)
	}
	got, err := f.svc.Submit(ctx, f.actor, f.sub, s.Version)
	if err != nil || got.Late {
		t.Fatalf("延ばした後: %+v %v", got, err)
	}
	o, err := f.svc.SaveDraft(ctx, f.actor, other, 1, json.RawMessage(`{"name":"展示"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Submit(ctx, f.actor, other, o.Version); !errors.Is(err, domain.ErrLate) {
		t.Fatalf("ほかの団体: %v", err)
	}
	if err := extend(ext, o.ParticipationID); err != nil {
		t.Fatal(err)
	}
	f.now = ext.Add(time.Minute)
	if _, err := f.svc.Submit(ctx, f.actor, other, o.Version); !errors.Is(err, domain.ErrLate) {
		t.Fatalf("延ばした締切の後: %v", err)
	}
	if err := f.svc.CancelDueExtension(ctx, rules.RequirementID, o.ParticipationID); err != nil {
		t.Fatal(err)
	}
	if last := ev.due[len(ev.due)-1]; !last.DueAt.Equal(due) {
		t.Fatalf("取り消しのイベント: %+v", last)
	}
	if err := f.svc.CancelDueExtension(ctx, rules.RequirementID, o.ParticipationID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("二度目の取り消し: %v", err)
	}
	f.store.rules.DueAt = nil
	if err := extend(f.now.Add(time.Hour), o.ParticipationID); !errors.Is(err, ErrDueExtension) {
		t.Fatalf("締切のないフォーム: %v", err)
	}
}
