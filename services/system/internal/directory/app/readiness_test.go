package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// fakeDocs は承認されていない必要書類を返す（SPEC-11 の提出の代役）。
type fakeDocs struct{ pending []uuid.UUID }

func (f *fakeDocs) PendingRequired(_ context.Context, _ uuid.UUID) ([]uuid.UUID, error) {
	return f.pending, nil
}

// readinessFixture は年度・団体・店（準備中）を作る。書類の未了は pending で決める。
func readinessFixture(t *testing.T, pending []uuid.UUID) (*Service, *memStore, *fakeDocs, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	st := newMem()
	docs := &fakeDocs{pending: pending}
	svc := &Service{Store: st, Now: time.Now, Documents: docs}
	year, org, shop := uuid.New(), uuid.New(), uuid.New()
	st.years[year] = true
	st.orgs[org] = true
	if err := st.CreateParticipation(ctx, Participation{ID: shop, OrganizationID: org, FiscalYearID: year, Kind: domain.KindShop,
		Participation: domain.Participation{Status: domain.Applied}}); err != nil {
		t.Fatal(err)
	}
	for _, to := range []domain.Status{domain.Reviewing, domain.Confirmed, domain.Preparing} {
		if err := svc.ChangeStatus(ctx, shop, to, ""); err != nil {
			t.Fatal(err)
		}
	}
	return svc, st, docs, shop
}

// addFullShop は人数の規則を満たすだけの所属を入れる（販売3・調理4）。
func addFullShop(t *testing.T, svc *Service, shop uuid.UUID) {
	t.Helper()
	for _, r := range []struct {
		role domain.Role
		n    int
	}{{domain.RoleSeller, 3}, {domain.RoleCook, 4}} {
		for i := 0; i < r.n; i++ {
			if err := svc.AddMembership(context.Background(), shop, uuid.New(), r.role); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestChangeStatusReadyBlockedByPendingDocuments(t *testing.T) {
	ctx := context.Background()
	doc := uuid.New()
	svc, st, docs, shop := readinessFixture(t, []uuid.UUID{doc})
	addFullShop(t, svc, shop)
	// 書類が未了の間は、人数が揃っていても自動では出展可にならない
	if st.parts[shop].Status != domain.Preparing {
		t.Fatalf("書類が未了なのに出展可になった: %s", st.parts[shop].Status)
	}
	err := svc.ChangeStatus(ctx, shop, domain.Ready, "")
	if !errors.Is(err, domain.ErrDocumentsPending) {
		t.Fatalf("未了の書類があるのに出展可にできた: %v", err)
	}
	if st.parts[shop].Status != domain.Preparing {
		t.Fatalf("失敗した遷移で状態が変わった: %s", st.parts[shop].Status)
	}
	docs.pending = nil
	if err := svc.ChangeStatus(ctx, shop, domain.Ready, ""); err != nil {
		t.Fatalf("書類がそろったのに出展可にできない: %v", err)
	}
}

// 出展可にするのも戻すのも人が決める（10-FR-31）。書類・人数がそろっても欠けても、自動では変えない。
func TestReadyIsDecidedByPeople(t *testing.T) {
	ctx := context.Background()
	svc, st, _, shop := readinessFixture(t, nil)
	addFullShop(t, svc, shop)
	if st.parts[shop].Status != domain.Preparing {
		t.Fatalf("そろっただけで状態が変わった: %s", st.parts[shop].Status)
	}
	if err := svc.ChangeStatus(ctx, shop, domain.Ready, ""); err != nil {
		t.Fatal(err)
	}
	for _, m := range st.mems {
		if m.ParticipationID == shop && m.Role == domain.RoleSeller {
			if err := svc.RemoveMembership(ctx, true, shop, m.ID); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	if st.parts[shop].Status != domain.Ready {
		t.Fatalf("人数が欠けただけで状態が変わった: %s", st.parts[shop].Status)
	}
	if err := svc.ChangeStatus(ctx, shop, domain.Preparing, ""); err != nil {
		t.Fatalf("人が準備中へ戻せない: %v", err)
	}
}

// 書類も人数も足りなくても、人の判断で出展可にできる（10-FR-31）。状態の遷移の決まりは守る。
func TestReadyDespiteShortage(t *testing.T) {
	ctx := context.Background()
	svc, st, _, shop := readinessFixture(t, []uuid.UUID{uuid.New()})
	if err := svc.ChangeStatus(ctx, shop, domain.Ready, ""); err == nil {
		t.Fatal("足りないことを伝えずに出展可にした")
	}
	if err := svc.ReadyDespiteShortage(ctx, shop); err != nil {
		t.Fatal(err)
	}
	if st.parts[shop].Status != domain.Ready {
		t.Fatalf("出展可にならない: %s", st.parts[shop].Status)
	}
	if err := svc.ReadyDespiteShortage(ctx, shop); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("許されない遷移が通った: %v", err)
	}
}
