package app

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/outbox"
)

type fakeReps struct{ reps []uuid.UUID }

func (f fakeReps) RepresentativesOf(context.Context, uuid.UUID) ([]uuid.UUID, error) {
	return f.reps, nil
}

func TestStoppedSubscriberNoticeForEachRepresentative(t *testing.T) {
	store := &memInbox{}
	svc := &Service{Store: store, Now: func() time.Time { return time.Unix(0, 0) }}
	r1, r2 := uuid.New(), uuid.New()
	sub := StoppedSubscriber{Svc: svc, Recipients: fakeReps{reps: []uuid.UUID{r1, r2}}}

	pid := uuid.New()
	payload, _ := json.Marshal(map[string]any{"participationId": pid, "status": "suspended", "reason": "期限切れ"})
	if err := sub.Handle(context.Background(), outbox.Event{Payload: payload}); err != nil {
		t.Fatal(err)
	}
	if len(store.items) != 2 {
		t.Fatalf("want 2 notices, got %d", len(store.items))
	}
	for _, it := range store.items {
		if it.Kind != "notice" || it.Title != "参加が停止されました" || it.Body != "期限切れ" || it.Source != "directory" {
			t.Fatalf("bad notice: %+v", it)
		}
	}
	if store.items[0].PersonID != r1 || store.items[1].PersonID != r2 {
		t.Fatal("notices went to the wrong people")
	}
}

func TestStoppedSubscriberRejectedTitle(t *testing.T) {
	store := &memInbox{}
	svc := &Service{Store: store, Now: func() time.Time { return time.Unix(0, 0) }}
	sub := StoppedSubscriber{Svc: svc, Recipients: fakeReps{reps: []uuid.UUID{uuid.New()}}}
	payload, _ := json.Marshal(map[string]any{"participationId": uuid.New(), "status": "rejected", "reason": ""})
	if err := sub.Handle(context.Background(), outbox.Event{Payload: payload}); err != nil {
		t.Fatal(err)
	}
	if store.items[0].Title != "参加が不採択になりました" {
		t.Fatalf("title: %q", store.items[0].Title)
	}
}

func TestStoppedSubscriberBadPayload(t *testing.T) {
	sub := StoppedSubscriber{Svc: &Service{Store: &memInbox{}}, Recipients: fakeReps{}}
	if err := sub.Handle(context.Background(), outbox.Event{Payload: []byte(`{`)}); err == nil {
		t.Fatal("want error for bad payload")
	}
}

func TestReadySubscriberNotice(t *testing.T) {
	store := &memInbox{}
	svc := &Service{Store: store, Now: func() time.Time { return time.Unix(0, 0) }}
	rep, pid := uuid.New(), uuid.New()
	payload, _ := json.Marshal(map[string]any{"participationId": pid})
	if err := (ReadySubscriber{Svc: svc, Recipients: fakeReps{reps: []uuid.UUID{rep}}}).Handle(context.Background(), outbox.Event{Payload: payload}); err != nil {
		t.Fatal(err)
	}
	if len(store.items) != 1 || store.items[0].PersonID != rep || store.items[0].Title != "出展可になりました" ||
		store.items[0].Link != "/participations/"+pid.String() {
		t.Fatalf("%+v", store.items)
	}
}
