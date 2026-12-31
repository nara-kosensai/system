package app

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestShiftRequestReminder(t *testing.T) {
	p1 := uuid.New()
	store := &memInbox{}
	r := ShiftRequestReminder{
		Svc:    &Service{Store: store, Now: func() time.Time { return time.Unix(0, 0) }},
		People: fakePeople{1: p1},
	}
	due := time.Date(2026, 10, 30, 8, 0, 0, 0, time.UTC)
	// 人の記録がない旧ユーザー（3）は数えない
	n, err := r.RemindAvailability(context.Background(), map[int]*time.Time{1: &due, 3: &due})
	if err != nil || n != 1 || len(store.items) != 1 {
		t.Fatalf("sent = %d, %v, items = %+v", n, err, store.items)
	}
	it := store.items[0]
	if it.PersonID != p1 || it.Title != "シフトの希望が未提出" || it.Body != "締切：10/30 17:00" || it.Link != "/staff/shifts/requests" {
		t.Errorf("item = %+v", it)
	}
}
