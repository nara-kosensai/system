package app

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// decidedStore は判断の履歴と一覧の行を決めて返す記憶実装（DecidedQueue の判定を試す）。
type decidedStore struct {
	*memStore
	ids  []uuid.UUID
	rows []QueueRow
}

func (d decidedStore) DecidedSubmissions(context.Context, uuid.UUID, uuid.UUID) ([]uuid.UUID, error) {
	return d.ids, nil
}
func (d decidedStore) QueueRows(context.Context, uuid.UUID, uuid.UUID) ([]QueueRow, error) {
	return d.rows, nil
}

// 判断した人が今も担当で、状態が直し待ち・終わったものだけ出す。担当を外れた人や、判断していない提出は出さない。
func TestDecidedQueueOnlyWhileAssigneeAndDecided(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	person, fy := uuid.New(), uuid.New()
	mk := func(status string, assignee bool) QueueRow {
		return QueueRow{ID: uuid.New(), Status: status, Assignee: assignee, SubmittedAt: &now, CurrentStage: 1}
	}
	returned := mk(domain.StatusReturned, true)
	done := mk(domain.StatusApproved, true)
	removed := mk(domain.StatusReturned, false) // 担当を外れた
	notDecided := mk(domain.StatusReturned, true)
	draft := mk(domain.StatusDraft, true)
	st := decidedStore{
		memStore: newMemStore(baseRules()),
		ids:      []uuid.UUID{returned.ID, done.ID, removed.ID, draft.ID},
		rows:     []QueueRow{returned, done, removed, notDecided, draft},
	}
	s := &Service{Store: st, Now: func() time.Time { return now }}

	items, err := s.DecidedQueue(ctx, person, fy)
	if err != nil {
		t.Fatal(err)
	}
	got := map[uuid.UUID]bool{}
	for _, it := range items {
		got[it.SubmissionID] = true
	}
	if len(items) != 2 || !got[returned.ID] || !got[done.ID] {
		t.Fatalf("出すのは直し待ちと終わったの二件: got %d items %v", len(items), got)
	}
	if n := len(FilterByState(items, domain.QueueFixing)); n != 1 {
		t.Errorf("直し待ち: want 1, got %d", n)
	}
	if n := len(FilterByState(items, domain.QueueDone)); n != 1 {
		t.Errorf("終わった: want 1, got %d", n)
	}
}
