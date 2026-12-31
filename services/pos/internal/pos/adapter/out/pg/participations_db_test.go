package pg

import (
	"context"
	"errors"
	"testing"

	"github.com/fumikun/hr/services/pos/internal/pos/app"
	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// 店舗を結びつける模擬店の参加の候補（21-FR-75）。委員会だけが見られる
type fakeParticipations struct{ items []app.ShopParticipation }

func (f fakeParticipations) ShopParticipations(context.Context) ([]app.ShopParticipation, error) {
	return f.items, nil
}

func TestListShopParticipationsCommitteeOnly(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	want := []app.ShopParticipation{{ID: "0190a1b2-c3d4-4e5f-8a9b-0c1d2e3f4a5b", Name: "焼きそば", OrganizationName: "4S", FiscalYearName: "2026年度", Status: "confirmed"}}
	f.svc.Participations = fakeParticipations{items: want}

	got, err := f.svc.ListShopParticipations(ctx, f.committee)
	if err != nil || len(got) != 1 || got[0] != want[0] {
		t.Fatalf("委員会: %+v %v", got, err)
	}
	for _, a := range []app.Actor{f.manager, f.staff, f.outsider} {
		if _, err := f.svc.ListShopParticipations(ctx, a); !errors.Is(err, domain.ErrForbidden) {
			t.Errorf("委員会以外に候補を見せない（%v）: %v", a.Person, err)
		}
	}
}
