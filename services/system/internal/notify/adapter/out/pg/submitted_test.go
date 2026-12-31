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

// 未提出の判定と審査中の段（12-FR-20・21）。提出の表（SPEC-11）の状態で決まる。
func TestSubmittedAndStages(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	person, fy, org, part, tmpl, ver, req := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	_, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 's@example.test', 's', 'teacher')`, person)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, fy)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'club')`, org)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'exhibit', '企画')`, part, org, fy)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO participation_advisor (participation_id, person_id, fiscal_year_id) VALUES ($1, $2, $3)`, part, person, fy)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO form_template (id, name, created_at) VALUES ($1, '様式', now())`, tmpl)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO form_version (id, template_id, number, schema) VALUES ($1, $2, 1, '{}')`, ver, tmpl)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, due_at, status, created_at)
VALUES ($1, $2, '企画書', $3, true, now() + interval '3 days', 'published', now())`, req, fy, ver)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO review_stage (requirement_id, position, role, pass_rule, deadline_business_days) VALUES ($1, 1, 'supervising_teacher', 'one', 3)`, req)
	must(err)

	s := pg.NewReminderStore(tx.NewRunner(pool))
	// 提出の記録がない: 未提出
	if ok, err := s.Submitted(ctx, part, req); err != nil || ok {
		t.Fatalf("no submission: Submitted = %v, %v; want false", ok, err)
	}
	sub := uuid.New()
	setStatus := func(status string) {
		t.Helper()
		_, err := pool.Exec(ctx, `INSERT INTO submission (id, participation_id, requirement_id, status, current_stage, updated_at)
VALUES ($1, $2, $3, $4, 1, now()) ON CONFLICT (participation_id, requirement_id, respondent_person_id) DO UPDATE SET status = EXCLUDED.status`, sub, part, req, status)
		must(err)
	}
	setStatus("draft")
	if ok, _ := s.Submitted(ctx, part, req); ok {
		t.Fatal("draft should not count as submitted")
	}
	setStatus("returned")
	if ok, _ := s.Submitted(ctx, part, req); ok {
		t.Fatal("returned should be reminded again (団体が直して出し直す)")
	}
	setStatus("reviewing")
	if ok, _ := s.Submitted(ctx, part, req); !ok {
		t.Fatal("reviewing should count as submitted")
	}

	// 審査中の段: 開始時刻があるものだけ、担当教員に出る
	st := pg.NewStageStore(tx.NewRunner(pool))
	pending, err := st.PendingStages(ctx)
	must(err)
	if len(pending) != 0 {
		t.Fatalf("no stage_started_at yet: got %d", len(pending))
	}
	_, err = pool.Exec(ctx, `UPDATE submission SET stage_started_at = $1 WHERE id = $2`, time.Date(2026, 12, 18, 8, 0, 0, 0, time.UTC), sub)
	must(err)
	pending, err = st.PendingStages(ctx)
	must(err)
	if len(pending) != 1 || pending[0].BusinessDays != 3 || len(pending[0].Recipients) != 1 || pending[0].Recipients[0] != person {
		t.Fatalf("PendingStages = %+v", pending)
	}
	ok, err := st.ClaimStageAlert(ctx, sub, 1, person, time.Now())
	must(err)
	if !ok {
		t.Fatal("first claim should succeed")
	}
	if ok, _ := st.ClaimStageAlert(ctx, sub, 1, person, time.Now()); ok {
		t.Fatal("second claim should be refused")
	}
}
