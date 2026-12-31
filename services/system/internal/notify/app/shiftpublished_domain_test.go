package app

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/outbox"
	shiftdomain "github.com/fumikun/hr/services/system/internal/shift/domain"
)

// 割り当ての公開（旧 Hono と Go の割り当ての domain）が作るイベントを、この購読者がそのまま読めることを確かめる。
func TestShiftPublishedSubscriberReadsAssignmentEvent(t *testing.T) {
	p1 := uuid.New()
	start := time.Date(2026, 11, 7, 0, 0, 0, 0, time.UTC) // JST 9:00
	changes := []shiftdomain.ShiftChange{
		{UserID: 1, SlotID: 10, DepartmentID: 1, After: &shiftdomain.ShiftAt{PostID: 2, Post: "受付", StartsAt: start, EndsAt: start.Add(time.Hour)}},
	}
	payload, err := json.Marshal(shiftdomain.PublishedEvent(true, "総務部", changes))
	if err != nil {
		t.Fatal(err)
	}
	store := &memInbox{}
	sub := ShiftPublishedSubscriber{
		Svc:    &Service{Store: store, Now: func() time.Time { return time.Unix(0, 0) }},
		People: fakePeople{1: p1},
	}
	if err := sub.Handle(context.Background(), outbox.Event{Payload: payload}); err != nil {
		t.Fatalf("handle: %v (payload %s)", err, payload)
	}
	if len(store.items) != 1 {
		t.Fatalf("items = %+v", store.items)
	}
	got := store.items[0]
	if got.PersonID != p1 || got.Title != "シフトの公開（総務部）" || got.Body != "11/7 09:00–10:00 受付" {
		t.Errorf("item = %+v", got)
	}
}
