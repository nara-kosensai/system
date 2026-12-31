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
	"github.com/fumikun/hr/services/system/internal/directory/app"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// 取込ジョブ: 待つ → 取る（一件だけ）→ 終える（CSV は消え、結果が残る）（10-FR-61）。
func TestImportJobRoundTrip(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	y, org, person := uuid.New(), uuid.New(), uuid.New()
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, y)
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'class')`, org)
	mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'rep@example.test', '代表', 'student')`, person)

	id := uuid.New()
	if err := s.CreateImportJob(ctx, app.ImportJob{ID: id, OrganizationID: org, FiscalYearID: y, RequestedBy: person, IsAdmin: false,
		CSV: "参加,種類,氏名,メール,役割\n", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	j, err := s.ClaimImportJob(ctx)
	if err != nil || j.ID != id || j.CSV == "" {
		t.Fatalf("取り出し: %+v %v", j, err)
	}
	if _, err := s.ClaimImportJob(ctx); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("同じ取込を二度取れた: %v", err)
	}
	if err := s.FinishImportJob(ctx, id, app.JobApplied, []app.ImportPreviewRow{{Line: 2, Email: "a@example.test", Participation: "店A", Role: "member", Action: "add"}}, ""); err != nil {
		t.Fatal(err)
	}
	got, err := s.ImportJobByID(ctx, id)
	if err != nil || got.Status != app.JobApplied || len(got.Result) != 1 || got.Result[0].Action != "add" {
		t.Fatalf("終わった取込: %+v %v", got, err)
	}
	var left string
	if err := pool.QueryRow(ctx, `SELECT csv FROM roster_import_job WHERE id = $1`, id).Scan(&left); err != nil || left != "" {
		t.Fatalf("CSV が残った: %q %v", left, err)
	}
}

// 実行中のまま止まった取込（10分以上前に始まった）は、取り直せる。新しい実行中のものは取らない。
func TestImportJobReclaimsStaleRunning(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	y, org, person := uuid.New(), uuid.New(), uuid.New()
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, y)
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'class')`, org)
	mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'rep@example.test', '代表', 'student')`, person)
	fresh, stale := uuid.New(), uuid.New()
	for _, c := range []struct {
		id  uuid.UUID
		age string
	}{{stale, "20 minutes"}, {fresh, "1 minute"}} {
		mustExec(`INSERT INTO roster_import_job (id, organization_id, fiscal_year_id, requested_by, is_admin, csv, status, created_at, started_at)
VALUES ($1, $2, $3, $4, false, 'x', 'running', now() - interval '30 minutes', now() - $5::interval)`, c.id, org, y, person, c.age)
	}
	j, err := s.ClaimImportJob(ctx)
	if err != nil || j.ID != stale {
		t.Fatalf("止まった取込を取り直せない: %+v %v", j, err)
	}
	if _, err := s.ClaimImportJob(ctx); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("新しい実行中の取込を取った: %v", err)
	}
}
