package app

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// 参加の作成と所属の追加は、提出を追従させるための通知を残す（SPEC-11 11-FR-13・72）。
func TestCreateAndMembershipPublishEvents(t *testing.T) {
	ctx := context.Background()
	st := newMem()
	ev := &recordingEvents{}
	svc := &Service{Store: st, Now: time.Now, Events: ev}
	org, year := uuid.New(), uuid.New()
	st.orgs[org] = true
	st.years[year] = true

	id, err := svc.CreateParticipation(ctx, org, year, domain.KindShop, "店A")
	if err != nil {
		t.Fatal(err)
	}
	if len(ev.topics) != 1 || ev.topics[0] != TopicParticipationCreated {
		t.Fatalf("参加の作成の通知: %v", ev.topics)
	}

	person := uuid.New()
	if err := svc.AddMembership(ctx, id, person, domain.RoleSeller); err != nil {
		t.Fatal(err)
	}
	if len(ev.topics) != 2 || ev.topics[1] != TopicMembershipChanged {
		t.Fatalf("所属の追加の通知: %v", ev.topics)
	}

	// 通知の先がなくても動く（配線の試験など）
	svc.Events = nil
	if _, err := svc.CreateParticipation(ctx, org, year, domain.KindExhibit, "展示A"); err != nil {
		t.Fatal(err)
	}
}
