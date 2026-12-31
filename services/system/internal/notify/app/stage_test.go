package app

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/notify/domain"
)

type memClosed struct{}

func (memClosed) ClosedDays(context.Context, time.Time, time.Time) ([]time.Time, error) {
	return nil, nil
}

type memStage struct {
	stages  []PendingStage
	claimed map[string]bool
}

func (m *memStage) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

func (m *memStage) PendingStages(context.Context) ([]PendingStage, error) { return m.stages, nil }

func (m *memStage) ClaimStageAlert(_ context.Context, sub uuid.UUID, pos int, person uuid.UUID, _ time.Time) (bool, error) {
	key := sub.String() + string(rune(pos)) + person.String()
	if m.claimed[key] {
		return false, nil
	}
	m.claimed[key] = true
	return true, nil
}

// 段の期限（12-FR-21）: 過ぎた段だけ、審査者と責任者に一度ずつ知らせる。
func TestStageAlertsOverdueOnce(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	started := time.Date(2026, 12, 14, 10, 0, 0, 0, domain.JST) // 月曜。3営業日後は木曜 12/17
	store := &memStage{claimed: map[string]bool{}, stages: []PendingStage{
		{SubmissionID: uuid.New(), Position: 1, RequirementName: "企画書", StartedAt: started, BusinessDays: 3, Recipients: []uuid.UUID{a, b}},
		{SubmissionID: uuid.New(), Position: 1, RequirementName: "まだ大丈夫", StartedAt: time.Date(2026, 12, 18, 10, 0, 0, 0, domain.JST), BusinessDays: 3, Recipients: []uuid.UUID{a}},
	}}
	inbox := &memInbox{}
	now := func() time.Time { return time.Date(2026, 12, 18, 8, 0, 0, 0, domain.JST) }
	al := &StageAlerts{Store: store, Inbox: &Service{Store: inbox, Now: now}, Calendar: memClosed{}, Now: now}
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if _, err := al.RunDaily(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(inbox.items) != 2 {
		t.Fatalf("items = %d, want 2 (過ぎた段の二人に一度ずつ)", len(inbox.items))
	}
}
