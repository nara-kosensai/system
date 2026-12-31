package app

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/outbox"
)

type fakePeople map[int32]uuid.UUID

func (f fakePeople) PeopleByLegacyID(context.Context, []int32) (map[int32]uuid.UUID, error) {
	return f, nil
}

func TestShiftPublishedSubscriber(t *testing.T) {
	p1, p2 := uuid.New(), uuid.New()
	const a = `{"postId":1,"post":"受付","startsAt":"2026-11-07T00:00:00.000Z","endsAt":"2026-11-07T01:00:00.000Z"}`
	const b = `{"postId":2,"post":"巡回","startsAt":"2026-11-07T02:30:00.000Z","endsAt":"2026-11-07T04:00:00.000Z"}`
	handle := func(payload string) []NewItem {
		t.Helper()
		store := &memInbox{}
		sub := ShiftPublishedSubscriber{
			Svc:    &Service{Store: store, Now: func() time.Time { return time.Unix(0, 0) }},
			People: fakePeople{1: p1, 2: p2},
		}
		if err := sub.Handle(context.Background(), outbox.Event{Payload: []byte(payload)}); err != nil {
			t.Fatal(err)
		}
		out := []NewItem{}
		for _, it := range store.items {
			out = append(out, NewItem{PersonID: it.PersonID, Title: it.Title, Body: it.Body, Link: it.Link})
		}
		return out
	}

	// 初めての公開: 予定をそのまま並べる。いなくなった人（3）は飛ばす
	got := handle(`{"initial":true,"department":"総務部","people":[{"userId":1,"changes":[{"before":null,"after":` + a + `}]},{"userId":3,"changes":[]}]}`)
	want := NewItem{PersonID: p1, Title: "シフトの公開（総務部）", Body: "11/7 09:00–10:00 受付", Link: "/staff/shifts/mine"}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("initial = %+v", got)
	}

	got = handle(`{"initial":false,"department":"総務部","people":[
	  {"userId":1,"changes":[{"before":` + a + `,"after":` + b + `}]},
	  {"userId":2,"changes":[{"before":` + a + `,"after":null},{"before":null,"after":` + b + `}]}]}`)
	if len(got) != 2 || got[0].Title != "シフトの変更（総務部）" {
		t.Fatalf("change = %+v", got)
	}
	if got[0].Body != "変更：11/7 09:00–10:00 受付 → 11/7 11:30–13:00 巡回" {
		t.Errorf("moved = %q", got[0].Body)
	}
	if got[1].Body != "取消：11/7 09:00–10:00 受付\n追加：11/7 11:30–13:00 巡回" {
		t.Errorf("swapped = %q", got[1].Body)
	}
}

func TestShiftPublishedSubscriberBadPayload(t *testing.T) {
	sub := ShiftPublishedSubscriber{Svc: &Service{Store: &memInbox{}}, People: fakePeople{}}
	if err := sub.Handle(context.Background(), outbox.Event{Payload: []byte(`{`)}); err == nil {
		t.Fatal("want error for bad payload")
	}
}
