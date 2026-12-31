package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

type noticeBox struct{ items []TodoItem }

func (b *noticeBox) AddNotice(_ context.Context, it TodoItem) error {
	b.items = append(b.items, it)
	return nil
}

// 11-FR-86: 審査の結果は出せる人に一件ずつ届く。本人たちの操作と、段の途中の承認は届かない。
func TestReviewResultNotices(t *testing.T) {
	person, part, req := uuid.New(), uuid.New(), uuid.New()
	for _, c := range []struct{ from, to, title string }{
		{domain.StatusReviewing, domain.StatusReturned, "差し戻し: 販売届"},
		{domain.StatusReviewing, domain.StatusApproved, "承認: 販売届"},
		{domain.StatusSubmitted, domain.StatusRejected, "却下: 販売届"},
		{domain.StatusApproved, domain.StatusReturned, "承認の取り消し: 販売届"},
		{domain.StatusDraft, domain.StatusApproved, ""},
		{domain.StatusDraft, domain.StatusSubmitted, ""},
		{domain.StatusSubmitted, domain.StatusReviewing, ""},
		{domain.StatusSubmitted, domain.StatusDraft, ""},
		{"", domain.StatusNotStarted, ""},
	} {
		box := &noticeBox{}
		n := &FormNotices{Inbox: box, Store: &memStore{rules: Rules{Name: "販売届"},
			recipients: []Recipient{{PersonID: person, ParticipationID: part}, {PersonID: person, ParticipationID: part}}}}
		if err := n.StatusChanged(context.Background(), StatusChanged{ParticipationID: part, RequirementID: req, From: c.from, To: c.to, Reason: "住所が違う"}); err != nil {
			t.Fatal(err)
		}
		if c.title == "" {
			if len(box.items) != 0 {
				t.Fatalf("%s→%s で通知: %+v", c.from, c.to, box.items)
			}
			continue
		}
		if len(box.items) != 1 || box.items[0].Title != c.title || box.items[0].PersonID != person ||
			box.items[0].Link != "/orgs/"+part.String()+"/submissions/"+req.String() {
			t.Fatalf("%s→%s: %+v", c.from, c.to, box.items)
		}
		if strings.Contains(box.items[0].Body, "住所が違う") {
			t.Fatal("理由が本文に入っている")
		}
	}
}

func TestOpenedNoticeHasDueDate(t *testing.T) {
	box := &noticeBox{}
	n := &FormNotices{Inbox: box, Store: &memStore{recipients: []Recipient{{PersonID: uuid.New(), ParticipationID: uuid.New()}}}}
	due := time.Date(2026, 9, 1, 14, 59, 0, 0, time.UTC)
	if err := n.Opened(context.Background(), RequirementOpened{RequirementID: uuid.New(), Name: "電力使用願", DueAt: &due}); err != nil {
		t.Fatal(err)
	}
	if len(box.items) != 1 || box.items[0].Title != "新しいフォーム: 電力使用願" || box.items[0].Body != "締切: 2026年9月1日 23時59分" {
		t.Fatalf("%+v", box.items)
	}
}

// 11-FR-87: 締切の変更は、その参加の人だけに届く。
func TestDueChangedNotice(t *testing.T) {
	box, person, part, req := &noticeBox{}, uuid.New(), uuid.New(), uuid.New()
	n := &FormNotices{Inbox: box, Store: &memStore{rules: Rules{Name: "販売届"},
		recipients: []Recipient{{PersonID: uuid.New(), ParticipationID: uuid.New()}, {PersonID: person, ParticipationID: part}}}}
	at := time.Date(2026, 9, 1, 14, 59, 0, 0, time.UTC)
	if err := n.DueChanged(context.Background(), DueChanged{RequirementID: req, ParticipationID: part, DueAt: at}); err != nil {
		t.Fatal(err)
	}
	if len(box.items) != 1 || box.items[0].PersonID != person || box.items[0].Title != "締切の変更: 販売届" || box.items[0].Body != "締切: 2026年9月1日 23時59分" {
		t.Fatalf("%+v", box.items)
	}
}
