package pg_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/documents/submission/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/documents/submission/app"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// 閲覧の問い合わせ（11-FR-72・79）: 所属の役割、参加の提出の一覧、改訂からの提出、結果を見てよい人。
func TestMemberAndSubmissionQueries(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	member, outsider, respondent := uuid.New(), uuid.New(), uuid.New()
	fy, org, org2, part1, part2, tpl, ver, req := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, p := range []uuid.UUID{member, outsider, respondent} {
		mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, $2, '閲覧テスト', 'student')`, p, p.String()+"@example.invalid")
	}
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 992, 'テスト年度3')`, fy)
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体3', 'club')`, org)
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体4', 'club')`, org2)
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', '店3')`, part1, org, fy)
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', '店4')`, part2, org2, fy)
	mustExec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'cook')`, uuid.New(), part1, member)
	mustExec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'representative')`, uuid.New(), part1, member)
	mustExec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, '調査', $2)`, tpl, now)
	mustExec(`INSERT INTO form_version (id, template_id, number, schema, published_at) VALUES ($1, $2, 1, '{"type":"object"}'::jsonb, $3)`, ver, tpl, now)
	mustExec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, due_at, status, created_at)
VALUES ($1, $2, '調査', $3, true, $4, 'published', $5)`, req, fy, ver, now.Add(time.Hour), now)

	s := pg.NewStore(tx.NewRunner(pool))
	rv := pg.NewReviewers(tx.NewRunner(pool))
	mk := func(part uuid.UUID, resp *uuid.UUID) uuid.UUID {
		t.Helper()
		id := uuid.New()
		if err := s.Create(ctx, app.Submission{ID: id, ParticipationID: part, RequirementID: req, RespondentID: resp,
			Status: domain.StatusNotStarted, Version: 1, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	sub1 := mk(part1, nil)
	sub2 := mk(part1, &respondent)
	mk(part2, nil)

	// 所属の役割（所属でなければ空）
	roles, err := rv.MemberRoles(ctx, member, part1)
	if err != nil || len(roles) != 2 || roles[0] != "cook" || roles[1] != "representative" {
		t.Fatalf("所属の役割: %v %v", roles, err)
	}
	if roles, err := rv.MemberRoles(ctx, outsider, part1); err != nil || len(roles) != 0 {
		t.Fatalf("所属でない人の役割: %v %v", roles, err)
	}

	// 参加の提出は要件・ID の順
	list, err := s.ListByParticipation(ctx, part1)
	if err != nil || len(list) != 2 {
		t.Fatalf("参加の提出: %d件 %v", len(list), err)
	}
	seen := map[uuid.UUID]bool{}
	for _, v := range list {
		seen[v.ID] = true
		if v.ParticipationID != part1 {
			t.Errorf("ほかの参加の提出が混ざる: %+v", v)
		}
	}
	if !seen[sub1] || !seen[sub2] {
		t.Errorf("提出の ID が違う: %v", seen)
	}
	if got, err := s.ListByParticipation(ctx, uuid.New()); err != nil || len(got) != 0 {
		t.Errorf("提出のない参加: %v %v", got, err)
	}

	// 改訂から提出を引く
	rev := uuid.New()
	if err := s.AddRevision(ctx, app.Revision{ID: rev, SubmissionID: sub1, Number: 1, Data: []byte(`{}`), SubmittedBy: member, SubmittedAt: now}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.SubmissionOfRevision(ctx, rev); err != nil || got != sub1 {
		t.Fatalf("改訂の提出: %v %v", got, err)
	}
	if _, err := s.SubmissionOfRevision(ctx, uuid.New()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("ない改訂: %v", err)
	}

}
