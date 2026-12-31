package app

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/notify/domain"
)

// memReminder は督促の保存先の模型。記録は（要件・参加・人・種類）で一意。
type memReminder struct {
	respondents []Deadline // 構成員ごとのアンケートの未回答（RespondentDeadlinesBetween 用）
	deadlines   []Deadline
	submitted   map[uuid.UUID]bool
	claimed     map[string]bool
}

func (m *memReminder) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

func (m *memReminder) DeadlinesBetween(_ context.Context, from, to time.Time) ([]Deadline, error) {
	var out []Deadline
	for _, d := range m.deadlines {
		if !d.DueAt.Before(from) && d.DueAt.Before(to) {
			out = append(out, d)
		}
	}
	return out, nil
}

func (m *memReminder) RespondentDeadlinesBetween(_ context.Context, from, to time.Time) ([]Deadline, error) {
	var out []Deadline
	for _, d := range m.respondents {
		if !d.DueAt.Before(from) && d.DueAt.Before(to) {
			out = append(out, d)
		}
	}
	return out, nil
}

func (m *memReminder) Submitted(_ context.Context, p, _ uuid.UUID) (bool, error) {
	return m.submitted[p], nil
}

func (m *memReminder) ClaimReminder(_ context.Context, req, p, person uuid.UUID, kind string, _ time.Time) (bool, error) {
	key := req.String() + p.String() + person.String() + kind
	if m.claimed[key] {
		return false, nil
	}
	m.claimed[key] = true
	return true, nil
}

// 同じ日に二度呼んでも、督促は一人一件（12-FR-23）。提出済みの参加には送らない。
func TestRemindersOncePerDayAndSkipSubmitted(t *testing.T) {
	due := time.Date(2026, 12, 25, 23, 59, 0, 0, domain.JST)
	req, doneP, openP := uuid.New(), uuid.New(), uuid.New()
	person := uuid.New()
	store := &memReminder{
		deadlines: []Deadline{
			{RequirementID: req, RequirementName: "企画書", FormName: "企画書様式", OrganizationName: "団体A", ParticipationID: doneP, PersonID: person, DueAt: due},
			{RequirementID: req, RequirementName: "企画書", FormName: "企画書様式", OrganizationName: "団体A", ParticipationID: openP, PersonID: person, DueAt: due},
		},
		submitted: map[uuid.UUID]bool{doneP: true},
		claimed:   map[string]bool{},
	}
	inbox := &memInbox{}
	r := &Reminders{Store: store, Inbox: &Service{Store: inbox, Now: time.Now}, Now: func() time.Time {
		return time.Date(2026, 12, 18, 8, 0, 0, 0, domain.JST)
	}}
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if _, err := r.RunDaily(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(inbox.items) != 1 {
		t.Fatalf("items = %d, want 1 (未提出の参加の、7日前の督促が一件だけ)", len(inbox.items))
	}
	it := inbox.items[0]
	if it.Body != "締切: 2026年12月25日 23時59分\n様式: 企画書様式\n団体: 団体A" {
		t.Errorf("body = %q", it.Body)
	}
	if it.Kind != domain.KindTodo || it.Source != "documents" || it.DueAt == nil {
		t.Errorf("unexpected item: %+v", it)
	}
}

// 構成員ごとのアンケートの未回答の人には、その人の受信箱へ督促を一人一件送る（AC §8.7）。
// 参加の提出の状態は見ない（回答者ごとの行だけで決まる）。
func TestRespondentRemindersGoToTheUnansweredPerson(t *testing.T) {
	due := time.Date(2026, 12, 25, 23, 59, 0, 0, domain.JST)
	req, part, performer := uuid.New(), uuid.New(), uuid.New()
	store := &memReminder{
		respondents: []Deadline{
			{RequirementID: req, RequirementName: "出演の確認", FormName: "出演様式", OrganizationName: "団体B", ParticipationID: part, PersonID: performer, DueAt: due, Respondent: true},
		},
		submitted: map[uuid.UUID]bool{part: true}, // 参加の提出は済んでいても、回答者には送る
		claimed:   map[string]bool{},
	}
	inbox := &memInbox{}
	r := &Reminders{Store: store, Inbox: &Service{Store: inbox, Now: time.Now}, Now: func() time.Time {
		return time.Date(2026, 12, 18, 8, 0, 0, 0, domain.JST)
	}}
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if _, err := r.RunDaily(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(inbox.items) != 1 || inbox.items[0].PersonID != performer {
		t.Fatalf("督促 = %+v, want one item for the respondent", inbox.items)
	}
}

func (m *memReminder) ResetReminders(context.Context, uuid.UUID, uuid.UUID, time.Time) error {
	return nil
}
