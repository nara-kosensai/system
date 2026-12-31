package pg_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/notify/adapter/out/pg"
)

// 締切の範囲の読み出しと、督促の記録の一意性（12-FR-20・23）。
func TestReminderStore(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewReminderStore(tx.NewRunner(pool))
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	person, fy, org, part, tmpl, ver, req := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	_, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'r@example.test', 'r', 'student')`, person)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, fy)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'club')`, org)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'exhibit', '企画')`, part, org, fy)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'representative')`, uuid.New(), part, person)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO form_template (id, name, created_at) VALUES ($1, '様式', now())`, tmpl)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO form_version (id, template_id, number, schema) VALUES ($1, $2, 1, '{}')`, ver, tmpl)
	must(err)
	due := time.Date(2026, 12, 25, 23, 59, 0, 0, time.FixedZone("JST", 9*3600))
	_, err = pool.Exec(ctx, `INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, due_at, status, created_at)
VALUES ($1, $2, '企画書', $3, true, $4, 'published', now())`, req, fy, ver, due)
	must(err)

	from, to := due.AddDate(0, 0, -1), due.AddDate(0, 0, 8)
	got, err := s.DeadlinesBetween(ctx, from, to)
	must(err)
	if len(got) != 1 || got[0].PersonID != person || got[0].ParticipationID != part || got[0].FormName != "様式" || got[0].OrganizationName != "団体" {
		t.Fatalf("DeadlinesBetween = %+v, want one row for the representative", got)
	}
	// 範囲の外（8日後より後）は出ない
	if got, _ := s.DeadlinesBetween(ctx, due.AddDate(0, 0, 9), due.AddDate(0, 0, 10)); len(got) != 0 {
		t.Errorf("out-of-range rows: %+v", got)
	}
	// 止まった参加は出ない
	_, err = pool.Exec(ctx, `UPDATE participation SET status = 'suspended' WHERE id = $1`, part)
	must(err)
	if got, _ := s.DeadlinesBetween(ctx, from, to); len(got) != 0 {
		t.Errorf("suspended participation included: %+v", got)
	}

	at := time.Now()
	ok, err := s.ClaimReminder(ctx, req, part, person, "day_before", at)
	must(err)
	if !ok {
		t.Fatal("first claim should succeed")
	}
	ok, err = s.ClaimReminder(ctx, req, part, person, "day_before", at)
	must(err)
	if ok {
		t.Fatal("second claim of the same reminder should be refused")
	}
}
