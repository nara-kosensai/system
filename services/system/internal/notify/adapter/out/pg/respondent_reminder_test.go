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

// 構成員ごとのアンケートの督促（AC §8.7）: 未回答の人だけに出る。回答済みや参加ごとの提出は出ない。
func TestRespondentDeadlinesOnlyUnanswered(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewReminderStore(tx.NewRunner(pool))
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	unanswered, answered := uuid.New(), uuid.New()
	fy, org, part, tmpl, ver, req := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, p := range []uuid.UUID{unanswered, answered} {
		_, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, $2, '出演者', 'student')`, p, p.String()+"@example.test")
		must(err)
	}
	_, err := pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, fy)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'club')`, org)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'stage', '舞台')`, part, org, fy)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'performer'), ($4, $2, $5, 'performer')`,
		uuid.New(), part, unanswered, uuid.New(), answered)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO form_template (id, name, created_at) VALUES ($1, '出演の確認', now())`, tmpl)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO form_version (id, template_id, number, schema) VALUES ($1, $2, 1, '{}')`, ver, tmpl)
	must(err)
	due := time.Date(2026, 12, 25, 23, 59, 0, 0, time.FixedZone("JST", 9*3600))
	_, err = pool.Exec(ctx, `INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, due_at, status, created_at, respondent_scope)
VALUES ($1, $2, '出演の確認', $3, false, $4, 'published', now(), 'member')`, req, fy, ver, due)
	must(err)
	// 未着手の人と、承認済みの人（回答済み）の提出
	for _, c := range []struct {
		person uuid.UUID
		status string
	}{{unanswered, "not_started"}, {answered, "approved"}} {
		_, err = pool.Exec(ctx, `INSERT INTO submission (id, participation_id, requirement_id, respondent_person_id, status, version, updated_at)
VALUES ($1, $2, $3, $4, $5, 1, now())`, uuid.New(), part, req, c.person, c.status)
		must(err)
	}

	from, to := due.AddDate(0, 0, -1), due.AddDate(0, 0, 8)
	got, err := s.RespondentDeadlinesBetween(ctx, from, to)
	must(err)
	if len(got) != 1 || got[0].PersonID != unanswered || !got[0].Respondent || got[0].RequirementID != req {
		t.Fatalf("RespondentDeadlinesBetween = %+v, want only the unanswered respondent", got)
	}
	// 代表者の督促（DeadlinesBetween）には、構成員ごとの回答を出さない（代表者の所属はない）
	rep, err := s.DeadlinesBetween(ctx, from, to)
	must(err)
	if len(rep) != 0 {
		t.Fatalf("DeadlinesBetween = %+v, want none (no representative)", rep)
	}
}
