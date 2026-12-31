package pg_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	docdomain "github.com/fumikun/hr/services/system/internal/documents/domain"
	"github.com/fumikun/hr/services/system/internal/documents/submission/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/documents/submission/app"
)

// 対象の条件（11-FR-10）: 追加項目の答えに合う参加だけが、提出の対象・出展可の必要・対象の一覧になる。答えがなければ合わない。
func TestRequirementTargetConditions(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	fy, tpl, ver := uuid.New(), uuid.New(), uuid.New()
	yes, no, none := uuid.New(), uuid.New(), uuid.New()
	cond, plain := uuid.New(), uuid.New()
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 993, 'テスト年度C')`, fy)
	// 参加ごとに団体を分ける（団体・年度・種類の組は一つ）
	for i, p := range []struct {
		id    uuid.UUID
		extra string
	}{{yes, `{"食品": "true"}`}, {no, `{"食品": "false"}`}, {none, `{}`}} {
		org := uuid.New()
		mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, $2, 'club')`, org, "団体C"+string(rune('a'+i)))
		mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, extra) VALUES ($1, $2, $3, 'shop', '店C', $4::jsonb)`, p.id, org, fy, p.extra)
	}
	mustExec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, '届出C', $2)`, tpl, now)
	mustExec(`INSERT INTO form_version (id, template_id, number, schema, published_at) VALUES ($1, $2, 1, '{"type":"object"}'::jsonb, $3)`, ver, tpl, now)
	mustExec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, target_kinds, required, status, created_at, target_conditions)
VALUES ($1, $2, '食品の届', $3, '{shop}', true, 'published', $4, '[{"key":"食品","values":["true"]}]')`, cond, fy, ver, now)
	mustExec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, target_kinds, required, status, created_at)
VALUES ($1, $2, '全部の届', $3, '{shop}', true, 'published', $4)`, plain, fy, ver, now)

	r := tx.NewRunner(pool)
	s := pg.NewStore(r)
	reviewers := pg.NewReviewers(r)
	svc := &app.Service{Store: s, Comments: s, Participations: reviewers, Events: nopEvents{}, Now: func() time.Time { return now }}
	conds := []docdomain.TargetCondition{{Key: "食品", Values: []string{"true"}}}

	// 答えの合う参加だけ（no は答えが違い、none は答えがない）
	ids, err := reviewers.ParticipationsFor(ctx, fy, []string{"shop"}, conds)
	if err != nil || !slices.Equal(ids, []uuid.UUID{yes}) {
		t.Fatalf("ParticipationsFor with conditions = %v, %v; want only yes", ids, err)
	}
	ids, err = reviewers.ParticipationsFor(ctx, fy, []string{"shop"}, nil)
	if err != nil || len(ids) != 3 {
		t.Fatalf("ParticipationsFor without conditions = %v, %v; want all 3", ids, err)
	}

	// 出展可の必要な要件・対象の要件
	pending, err := svc.PendingRequired(ctx, yes)
	if err != nil || !slices.Contains(pending, cond) {
		t.Fatalf("yes: PendingRequired = %v, %v; want the conditional requirement", pending, err)
	}
	for _, p := range []uuid.UUID{no, none} {
		pending, err = svc.PendingRequired(ctx, p)
		if err != nil || slices.Contains(pending, cond) || !slices.Contains(pending, plain) {
			t.Fatalf("%v: PendingRequired = %v, %v; want without the conditional requirement", p, pending, err)
		}
	}
	targets, err := s.PublishedTargets(ctx, no)
	if err != nil {
		t.Fatal(err)
	}
	for _, tg := range targets {
		if tg.RequirementID == cond {
			t.Fatalf("PublishedTargets(no) includes the conditional requirement")
		}
	}

	// 規則の読み（Rules）に条件が入る
	rules, err := s.Rules(ctx, cond)
	if err != nil || len(rules.TargetConditions) != 1 || rules.TargetConditions[0].Key != "食品" {
		t.Fatalf("Rules.TargetConditions = %+v, %v", rules.TargetConditions, err)
	}

	// 一覧の表の判定（対象の条件に合う参加の組）
	matches, err := pg.NewBoard(r).ConditionMatches(ctx, fy)
	if err != nil || len(matches) != 1 || matches[0].ParticipationID != yes || matches[0].RequirementID != cond {
		t.Fatalf("ConditionMatches = %+v, %v; want only (cond, yes)", matches, err)
	}
}
