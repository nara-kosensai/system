package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// memYears は YearStore の試験用の店
type memYears struct {
	years map[uuid.UUID]domain.FiscalYear
}

func (m *memYears) CreateFiscalYear(_ context.Context, fy domain.FiscalYear) error {
	for _, o := range m.years {
		if o.Number == fy.Number {
			return domain.ErrFiscalYearExists
		}
	}
	m.years[uuid.UUID(fy.ID)] = fy
	return nil
}
func (m *memYears) FiscalYear(_ context.Context, id uuid.UUID) (*domain.FiscalYear, error) {
	fy, ok := m.years[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return &fy, nil
}
func (m *memYears) ListFiscalYears(_ context.Context) ([]domain.FiscalYear, error) {
	var out []domain.FiscalYear
	for _, fy := range m.years {
		out = append(out, fy)
	}
	return out, nil
}
func (m *memYears) UpdateFiscalYear(_ context.Context, fy domain.FiscalYear) error {
	if _, ok := m.years[uuid.UUID(fy.ID)]; !ok {
		return domain.ErrNotFound
	}
	m.years[uuid.UUID(fy.ID)] = fy
	return nil
}
func (m *memYears) SetCurrentFiscalYear(_ context.Context, id uuid.UUID) error {
	if _, ok := m.years[id]; !ok {
		return domain.ErrNotFound
	}
	for k, fy := range m.years {
		fy.IsCurrent = k == id
		m.years[k] = fy
	}
	return nil
}

func fiscalYearService() (*Service, *memYears) {
	m := &memYears{years: map[uuid.UUID]domain.FiscalYear{}}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	return &Service{Years: m, Now: func() time.Time { return now }}, m
}

// 年度の作成・更新・状態の遷移・今の年度（10-FR-01）
func TestFiscalYearLifecycle(t *testing.T) {
	ctx := context.Background()
	svc, _ := fiscalYearService()

	if _, err := svc.CreateFiscalYear(ctx, false, 2026, nil, nil); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("管理者でない作成: %v", err)
	}
	d2 := time.Date(2027, 2, 2, 9, 0, 0, 0, time.UTC)
	d1 := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	fy, err := svc.CreateFiscalYear(ctx, true, 2026, []time.Time{d2, d1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if fy.Status != domain.FiscalYearPrep || fy.Name != "2026年度" || len(fy.Days) != 2 || !fy.Days[0].Equal(d1) {
		t.Fatalf("作った年度: %+v", fy)
	}
	if _, err := svc.CreateFiscalYear(ctx, true, 60, nil, nil); !errors.Is(err, domain.ErrFiscalYearInvalid) {
		t.Fatalf("西暦でない: %v", err)
	}
	if _, err := svc.CreateFiscalYear(ctx, true, 2026, nil, nil); !errors.Is(err, domain.ErrFiscalYearExists) {
		t.Fatalf("同じ年度: %v", err)
	}
	list, err := svc.ListFiscalYears(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("一覧: %+v %v", list, err)
	}
	if _, err := svc.GetFiscalYear(ctx, uuid.New()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("ない年度: %v", err)
	}

	// 一部だけ変える。準備期間は会期の初日より前でなければならない
	late := time.Date(2027, 2, 5, 0, 0, 0, 0, time.UTC)
	if _, err := svc.UpdateFiscalYear(ctx, true, uuid.UUID(fy.ID), FiscalYearPatch{PrepFrom: &late}); !errors.Is(err, domain.ErrFiscalYearInvalid) {
		t.Fatalf("準備が会期の後: %v", err)
	}
	early := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	up, err := svc.UpdateFiscalYear(ctx, true, uuid.UUID(fy.ID), FiscalYearPatch{PrepFrom: &early})
	if err != nil {
		t.Fatal(err)
	}
	if up.Name != "2026年度" || up.PrepFrom == nil || len(up.Days) != 2 {
		t.Fatalf("更新: %+v", up)
	}
	if _, err := svc.UpdateFiscalYear(ctx, false, uuid.UUID(fy.ID), FiscalYearPatch{PrepFrom: &early}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("管理者でない更新: %v", err)
	}

	// 状態は許された順だけ
	if _, err := svc.ChangeFiscalYearStatus(ctx, true, uuid.UUID(fy.ID), domain.FiscalYearClosed); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("準備から終了: %v", err)
	}
	if _, err := svc.ChangeFiscalYearStatus(ctx, true, uuid.UUID(fy.ID), "open"); !errors.Is(err, domain.ErrFiscalYearInvalid) {
		t.Fatalf("知らない状態: %v", err)
	}
	s, err := svc.ChangeFiscalYearStatus(ctx, true, uuid.UUID(fy.ID), domain.FiscalYearSession)
	if err != nil || s.Status != domain.FiscalYearSession {
		t.Fatalf("会期へ: %+v %v", s, err)
	}
	if got, _ := svc.GetFiscalYear(ctx, uuid.UUID(fy.ID)); got.Status != domain.FiscalYearSession {
		t.Fatalf("保存されていない: %s", got.Status)
	}
	if _, err := svc.ChangeFiscalYearStatus(ctx, false, uuid.UUID(fy.ID), domain.FiscalYearPrep); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("管理者でない変更: %v", err)
	}

	// 今の年度
	if err := svc.MakeCurrentFiscalYear(ctx, false, uuid.UUID(fy.ID)); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("管理者でない今の年度: %v", err)
	}
	fy2, err := svc.CreateFiscalYear(ctx, true, 2027, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.MakeCurrentFiscalYear(ctx, true, uuid.UUID(fy.ID)); err != nil {
		t.Fatal(err)
	}
	if err := svc.MakeCurrentFiscalYear(ctx, true, uuid.UUID(fy2.ID)); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.GetFiscalYear(ctx, uuid.UUID(fy.ID)); got.IsCurrent {
		t.Fatal("前の今の年度が外れていない")
	}
	if got, _ := svc.GetFiscalYear(ctx, uuid.UUID(fy2.ID)); !got.IsCurrent {
		t.Fatal("今の年度になっていない")
	}
}
