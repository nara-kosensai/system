package pg_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/directory/adapter/out/pg"
)

func TestPriorRecordsFromLastYear(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	y1, y2, org := uuid.New(), uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回'), ($2, 2, '第2回')`, y1, y2); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'class')`, org); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, status, status_reason, updated_at)
VALUES ($1, $2, $3, 'shop', '店', 'suspended', '衛生の指摘', now())`, uuid.New(), org, y1); err != nil {
		t.Fatal(err)
	}
	recs, err := s.PriorRecords(ctx, org, y2)
	if err != nil || len(recs) != 1 || recs[0].Reason != "衛生の指摘" || recs[0].FiscalYearNumber != 1 {
		t.Fatalf("前年の記録: %+v %v", recs, err)
	}
	// 初年度には前年がない
	if recs, _ := s.PriorRecords(ctx, org, y1); len(recs) != 0 {
		t.Fatalf("第1回に前年の記録: %+v", recs)
	}
}
