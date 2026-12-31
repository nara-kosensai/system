package pg_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/directory/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// 年度の往復・同じ回の一意・今の年度が一つだけ（10-FR-01）
func TestFiscalYearRoundTrip(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()

	d1 := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	d2 := time.Date(2027, 2, 2, 0, 0, 0, 0, time.UTC)
	prep := time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
	first := domain.FiscalYear{ID: [16]byte(uuid.New()), Number: 1, Name: "第1回", Days: []time.Time{d1, d2}, PrepFrom: &prep,
		Status: domain.FiscalYearPrep, CreatedAt: time.Now()}
	if err := s.CreateFiscalYear(ctx, first); err != nil {
		t.Fatal(err)
	}
	// 同じ回は作れない
	dup := first
	dup.ID = [16]byte(uuid.New())
	if err := s.CreateFiscalYear(ctx, dup); !errors.Is(err, domain.ErrFiscalYearExists) {
		t.Fatalf("同じ回: %v", err)
	}

	got, err := s.FiscalYear(ctx, uuid.UUID(first.ID))
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "第1回" || len(got.Days) != 2 || !got.Days[0].Equal(d1) || got.PrepFrom == nil || !got.PrepFrom.Equal(prep) {
		t.Fatalf("読み直し: %+v", got)
	}
	if got.Status != domain.FiscalYearPrep || got.IsCurrent || got.ApplicationDeadline != nil {
		t.Fatalf("既定の値: %+v", got)
	}
	if _, err := s.FiscalYear(ctx, uuid.New()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("ない年度: %v", err)
	}

	// 空の会期・準備期間なし
	second := domain.FiscalYear{ID: [16]byte(uuid.New()), Number: 2, Name: "第2回", Status: domain.FiscalYearPrep, CreatedAt: time.Now()}
	if err := s.CreateFiscalYear(ctx, second); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListFiscalYears(ctx)
	if err != nil || len(list) != 2 || list[0].Number != 2 || list[1].Number != 1 {
		t.Fatalf("一覧（回の新しい順）: %+v %v", list, err)
	}
	if got2, _ := s.FiscalYear(ctx, uuid.UUID(second.ID)); got2.PrepFrom != nil || len(got2.Days) != 0 {
		t.Fatalf("空の値: %+v", got2)
	}

	// 更新
	got.Name = "第1回（改）"
	got.Days = []time.Time{d2}
	got.PrepFrom = nil
	got.Status = domain.FiscalYearSession
	if err := s.UpdateFiscalYear(ctx, *got); err != nil {
		t.Fatal(err)
	}
	up, _ := s.FiscalYear(ctx, uuid.UUID(first.ID))
	if up.Name != "第1回（改）" || len(up.Days) != 1 || up.PrepFrom != nil || up.Status != domain.FiscalYearSession {
		t.Fatalf("更新: %+v", up)
	}
	missing := *got
	missing.ID = [16]byte(uuid.New())
	if err := s.UpdateFiscalYear(ctx, missing); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("ない年度の更新: %v", err)
	}

	// 今の年度は一つだけ
	if err := s.SetCurrentFiscalYear(ctx, uuid.UUID(first.ID)); err != nil {
		t.Fatal(err)
	}
	if err := s.SetCurrentFiscalYear(ctx, uuid.UUID(second.ID)); err != nil {
		t.Fatal(err)
	}
	a, _ := s.FiscalYear(ctx, uuid.UUID(first.ID))
	b, _ := s.FiscalYear(ctx, uuid.UUID(second.ID))
	if a.IsCurrent || !b.IsCurrent {
		t.Fatalf("今の年度: first=%v second=%v", a.IsCurrent, b.IsCurrent)
	}
	// ない年度を今にすると、今の年度は変わらない（取引が戻る）
	if err := s.SetCurrentFiscalYear(ctx, uuid.New()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("ない年度を今に: %v", err)
	}
	if b2, _ := s.FiscalYear(ctx, uuid.UUID(second.ID)); !b2.IsCurrent {
		t.Fatal("失敗したのに今の年度が外れた")
	}
}
