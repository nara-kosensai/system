package domain

import (
	"encoding/json"
	"testing"
	"time"
)

func hourAt(h int) time.Time { return time.Date(2026, 11, 7, h, 0, 0, 0, time.UTC) }

func TestIsoMillisKeepsMilliseconds(t *testing.T) {
	if got := IsoMillis(hourAt(9)); got != "2026-11-07T09:00:00.000Z" {
		t.Errorf("IsoMillis = %s", got)
	}
}

func TestDiffPublicationAddChangeRemove(t *testing.T) {
	published := []PublishedShift{
		{UserID: 1, SlotID: 10, DepartmentID: 1, ShiftAt: ShiftAt{PostID: 5, Post: "受付", StartsAt: hourAt(9), EndsAt: hourAt(10)}},
		{UserID: 2, SlotID: 11, DepartmentID: 1, ShiftAt: ShiftAt{PostID: 5, Post: "受付", StartsAt: hourAt(9), EndsAt: hourAt(10)}},
	}
	current := []PublishedShift{
		// 変わらない（持ち場の名前だけ変わっても、予定は同じ）
		{UserID: 1, SlotID: 10, DepartmentID: 1, ShiftAt: ShiftAt{PostID: 5, Post: "受付（改名）", StartsAt: hourAt(9), EndsAt: hourAt(10)}},
		// 時間が変わった
		{UserID: 2, SlotID: 11, DepartmentID: 1, ShiftAt: ShiftAt{PostID: 5, Post: "受付", StartsAt: hourAt(11), EndsAt: hourAt(12)}},
		// 追加
		{UserID: 3, SlotID: 12, DepartmentID: 1, ShiftAt: ShiftAt{PostID: 6, Post: "巡回", StartsAt: hourAt(13), EndsAt: hourAt(14)}},
	}
	changes := DiffPublication(published, current)
	if len(changes) != 2 {
		t.Fatalf("changes = %+v, want 2", changes)
	}
	if changes[0].UserID != 2 || changes[0].Before == nil || changes[0].After == nil {
		t.Errorf("first change = %+v, want a time change for user 2", changes[0])
	}
	if changes[1].UserID != 3 || changes[1].Before != nil || changes[1].After == nil {
		t.Errorf("second change = %+v, want an addition for user 3", changes[1])
	}
}

func TestDiffPublicationRemovalComesLast(t *testing.T) {
	published := []PublishedShift{{UserID: 4, SlotID: 20, DepartmentID: 1, ShiftAt: ShiftAt{PostID: 5, StartsAt: hourAt(9), EndsAt: hourAt(10)}}}
	changes := DiffPublication(published, nil)
	if len(changes) != 1 || changes[0].Before == nil || changes[0].After != nil {
		t.Errorf("removal = %+v", changes)
	}
}

func TestPublishedEventShapeMatchesSubscriber(t *testing.T) {
	changes := []ShiftChange{
		{UserID: 7, SlotID: 2, DepartmentID: 1, After: &ShiftAt{PostID: 5, Post: "受付", StartsAt: hourAt(11), EndsAt: hourAt(12)}},
		{UserID: 7, SlotID: 1, DepartmentID: 1, Before: &ShiftAt{PostID: 5, Post: "受付", StartsAt: hourAt(9), EndsAt: hourAt(10)}},
	}
	b, err := json.Marshal(PublishedEvent(false, "本部", changes))
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"initial":false,"department":"本部","people":[{"userId":7,"changes":[` +
		`{"before":{"postId":5,"post":"受付","startsAt":"2026-11-07T09:00:00.000Z","endsAt":"2026-11-07T10:00:00.000Z"},"after":null},` +
		`{"before":null,"after":{"postId":5,"post":"受付","startsAt":"2026-11-07T11:00:00.000Z","endsAt":"2026-11-07T12:00:00.000Z"}}` +
		`]}]}`
	if string(b) != want {
		t.Errorf("payload =\n%s\nwant\n%s", b, want)
	}
}

func TestShiftAtRoundTripsJSONB(t *testing.T) {
	a := ShiftAt{PostID: 3, Post: "全体", StartsAt: hourAt(9), EndsAt: hourAt(10)}
	b, _ := json.Marshal(a)
	var back ShiftAt
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if !SameShift(a, back) || back.Post != "全体" {
		t.Errorf("round trip = %+v", back)
	}
}
