package pg

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/pos/internal/pos/app"
	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// 取り込みの画面で選ぶ販売届の一覧（21-FR-76）。店長と委員会だけが見られ、参加のない店舗では空
func TestSalesNoticeFormsAccessAndParticipation(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	want := []app.NoticeForm{{RequirementID: uuid.New(), Name: "模擬店の販売届", Schema: json.RawMessage(`{"type":"object"}`)}}
	f.svc.Notice = fakeNotice{forms: want}

	// 参加のない店舗は、販売届がないので空（担当・店長・委員会とも）
	got, err := f.svc.SalesNoticeForms(ctx, f.manager, f.shop.ID)
	if err != nil || len(got) != 0 {
		t.Fatalf("参加のない店舗: %+v %v", got, err)
	}

	pid := uuid.New()
	sh, err := f.svc.CreateShop(ctx, f.committee, app.NewShop{Code: "forms-pid", Name: "販売届の店", ParticipationID: &pid})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.PutMember(ctx, f.committee, sh.ID, f.manager.Person, domain.RoleManager); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.PutMember(ctx, f.manager, sh.ID, f.staff.Person, domain.RoleStaff); err != nil {
		t.Fatal(err)
	}

	// 店長と委員会は一覧が見られる
	for _, a := range []app.Actor{f.manager, f.committee} {
		got, err := f.svc.SalesNoticeForms(ctx, a, sh.ID)
		if err != nil || len(got) != 1 || got[0].RequirementID != want[0].RequirementID || got[0].Name != "模擬店の販売届" {
			t.Errorf("一覧 %v: %+v %v", a.Person, got, err)
		}
	}
	// 担当（取り込みは店長）と、関係のない人は見られない
	if _, err := f.svc.SalesNoticeForms(ctx, f.staff, sh.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("担当に一覧を見せない: %v", err)
	}
	if _, err := f.svc.SalesNoticeForms(ctx, f.outsider, sh.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("関係のない人: %v", err)
	}
}
