package app

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

func TestFilterByStateKeepsOnlyThatState(t *testing.T) {
	items := []ReviewItem{
		{Status: domain.StatusSubmitted},
		{Status: domain.StatusReturned},
		{Status: domain.StatusApproved},
		{Status: domain.StatusReviewing},
	}
	if got := FilterByState(items, domain.QueueWaiting); len(got) != 2 {
		t.Fatalf("審査待ち: want 2, got %d", len(got))
	}
	if got := FilterByState(items, domain.QueueFixing); len(got) != 1 || got[0].Status != domain.StatusReturned {
		t.Fatalf("直し待ち: %+v", got)
	}
	if got := FilterByState(items, domain.QueueDone); len(got) != 1 {
		t.Fatalf("終わった: want 1, got %d", len(got))
	}
}

// 再提出で変わった数は、直前の改訂と今の改訂の差分の件数。改訂が一つなら 0。
func TestChangedSinceLast(t *testing.T) {
	ctx := context.Background()
	f := newAccessFixture(t, accessRules())
	id := f.sub.ID
	if n, err := f.svc.ChangedSinceLast(ctx, id); err != nil || n != 0 {
		t.Fatalf("改訂なし: n=%d err=%v", n, err)
	}
	f.store.revs[id] = []Revision{{ID: uuid.New(), SubmissionID: id, Number: 1,
		Data: json.RawMessage(`{"name":"模擬店","fee":100}`)}}
	if n, _ := f.svc.ChangedSinceLast(ctx, id); n != 0 {
		t.Fatalf("改訂が一つ: want 0, got %d", n)
	}
	f.store.revs[id] = append(f.store.revs[id], Revision{ID: uuid.New(), SubmissionID: id, Number: 2,
		Data: json.RawMessage(`{"name":"模擬店（改）","fee":200}`)})
	if n, err := f.svc.ChangedSinceLast(ctx, id); err != nil || n != 2 {
		t.Fatalf("二つの項目が変わった: want 2, got %d (err=%v)", n, err)
	}
}
