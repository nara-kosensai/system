package pg_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/directory/adapter/out/pg"
)

// 担当教員の名前とメールを、名前の順に返す（10-FR-21）。
func TestAdvisorPeopleReturnsNamesAndEmails(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	year, org, p1 := uuid.New(), uuid.New(), uuid.New()
	tA, tB := uuid.New(), uuid.New()
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, year)
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'class')`, org)
	mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'advisor-b@example.invalid', '山田', 'teacher')`, tB)
	mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'advisor-a@example.invalid', '佐藤', 'teacher')`, tA)
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', '店')`, p1, org, year)

	if err := s.SetAdvisors(ctx, p1, year, []uuid.UUID{tB, tA}); err != nil {
		t.Fatal(err)
	}
	got, err := s.AdvisorPeople(ctx, p1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("担当の人数: %d", len(got))
	}
	if got[0].PersonID != tA || got[0].DisplayName != "佐藤" || got[0].Email != "advisor-a@example.invalid" {
		t.Fatalf("1人目: %+v", got[0])
	}
	if got[1].PersonID != tB || got[1].DisplayName != "山田" || got[1].Email != "advisor-b@example.invalid" {
		t.Fatalf("2人目: %+v", got[1])
	}
	none, err := s.AdvisorPeople(ctx, uuid.New())
	if err != nil || len(none) != 0 {
		t.Fatalf("担当がないのに %d 件: %v", len(none), err)
	}
}
