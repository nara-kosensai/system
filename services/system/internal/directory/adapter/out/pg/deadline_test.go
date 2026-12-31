package pg_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/directory/adapter/out/pg"
)

// 応募の締切を決めて読み、空にできる（10-FR-33）。
func TestFiscalYearDeadlineRoundTrip(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	y := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, y); err != nil {
		t.Fatal(err)
	}
	if dl, err := s.FiscalYearDeadline(ctx, y); err != nil || dl != nil {
		t.Fatalf("初めは締切なし: %v %v", dl, err)
	}
	want := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	if err := s.SetFiscalYearDeadline(ctx, y, &want); err != nil {
		t.Fatal(err)
	}
	if dl, err := s.FiscalYearDeadline(ctx, y); err != nil || dl == nil || !dl.Equal(want) {
		t.Fatalf("締切の読み: %v %v", dl, err)
	}
	if err := s.SetFiscalYearDeadline(ctx, y, nil); err != nil {
		t.Fatal(err)
	}
	if dl, _ := s.FiscalYearDeadline(ctx, y); dl != nil {
		t.Fatalf("空にできない: %v", dl)
	}
}
