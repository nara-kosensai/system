package pg_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/documents/submission/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/documents/submission/app"
)

// 要件の公開で、対象の種類の参加ごとに未着手の提出ができる（11-FR-13）。対象外の種類は作らない。
func TestOpenRequirementCreatesForTargetKind(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	fy, org1, org2, tpl, ver, req := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	shop, exhibit := uuid.New(), uuid.New()
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 992, 'テスト年度3')`, fy)
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体A', 'club'), ($2, '団体B', 'club')`, org1, org2)
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', '店A')`, shop, org1, fy)
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'exhibit', '展示B')`, exhibit, org2, fy)
	mustExec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, '販売届', $2)`, tpl, now)
	mustExec(`INSERT INTO form_version (id, template_id, number, schema, published_at) VALUES ($1, $2, 1, '{"type":"object"}'::jsonb, $3)`, ver, tpl, now)
	mustExec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, target_kinds, required, status, created_at)
VALUES ($1, $2, '販売届', $3, '{shop}', true, 'published', $4)`, req, fy, ver, now)

	r := tx.NewRunner(pool)
	s := pg.NewStore(r)
	svc := &app.Service{Store: s, Comments: s, Participations: pg.NewReviewers(r), Events: nopEvents{}, Now: func() time.Time { return now }}
	n, err := svc.OpenRequirement(ctx, req)
	if err != nil || n != 1 {
		t.Fatalf("対象の参加の提出の作成: %d %v", n, err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM submission WHERE requirement_id = $1 AND participation_id = $2 AND status = 'not_started'`, req, shop).Scan(&count); err != nil || count != 1 {
		t.Fatalf("店の提出: %d %v", count, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM submission WHERE requirement_id = $1`, req).Scan(&count); err != nil || count != 1 {
		t.Fatalf("対象外の展示に提出を作った: %d %v", count, err)
	}
	// 対象を模擬店と展示の両方にすると、参加ごとに一つずつできる（11-FR-10）
	both := uuid.New()
	mustExec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, target_kinds, required, status, created_at)
VALUES ($1, $2, '共通の届', $3, '{shop,exhibit}', true, 'published', $4)`, both, fy, ver, now)
	if n, err := svc.OpenRequirement(ctx, both); err != nil || n != 2 {
		t.Fatalf("複数の種類の対象: %d %v", n, err)
	}
}

// 回答の単位が member のアンケートは、構成員ごとに提出を作る（11-FR-72）。
func TestOpenMemberScopeSurveyCreatesPerPerson(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	fy, org, tpl, ver, req, shop := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	p1, p2 := uuid.New(), uuid.New()
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 993, 'テスト年度4')`, fy)
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体C', 'club')`, org)
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'stage', 'ステージ')`, shop, org, fy)
	mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'mem1@example.invalid', '出演者1', 'student'), ($2, 'mem2@example.invalid', '出演者2', 'student')`, p1, p2)
	mustExec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'performer'), ($4, $2, $5, 'performer')`, uuid.New(), shop, p1, uuid.New(), p2)
	mustExec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, 'アンケート', $2)`, tpl, now)
	mustExec(`INSERT INTO form_version (id, template_id, number, schema, published_at) VALUES ($1, $2, 1, '{"type":"object"}'::jsonb, $3)`, ver, tpl, now)
	mustExec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, target_kinds, required, status, created_at, respondent_scope)
VALUES ($1, $2, '出演者アンケート', $3, '{stage}', false, 'published', $4, 'member')`, req, fy, ver, now)

	r := tx.NewRunner(pool)
	s := pg.NewStore(r)
	svc := &app.Service{Store: s, Comments: s, Participations: pg.NewReviewers(r), Events: nopEvents{}, Now: func() time.Time { return now }}
	n, err := svc.OpenRequirement(ctx, req)
	if err != nil || n != 2 {
		t.Fatalf("構成員ごとの提出: %d %v", n, err)
	}
	var withPerson int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM submission WHERE requirement_id = $1 AND respondent_person_id IS NOT NULL`, req).Scan(&withPerson); err != nil || withPerson != 2 {
		t.Fatalf("回答者の付いた提出: %d %v", withPerson, err)
	}
}
