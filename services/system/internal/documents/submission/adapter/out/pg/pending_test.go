package pg_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/documents/submission/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/documents/submission/app"
)

// 出展可を妨げる必要な要件（10-FR-31・11-FR-78）。必須・公開済み・対象の種類が合い、承認されていないものだけ返す。
func TestPendingRequiredDocuments(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	fy, org, tpl, ver, shop, p1, p2 := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	docReq, surveyReq, exhibitReq, draftReq, memberReq := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 994, 'テスト年度5')`, fy)
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体D', 'club')`, org)
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', '店D')`, shop, org, fy)
	mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'pend1@example.invalid', '人1', 'student'), ($2, 'pend2@example.invalid', '人2', 'student')`, p1, p2)
	mustExec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'performer'), ($4, $2, $5, 'performer')`, uuid.New(), shop, p1, uuid.New(), p2)
	mustExec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, '届出', $2)`, tpl, now)
	mustExec(`INSERT INTO form_version (id, template_id, number, schema, published_at) VALUES ($1, $2, 1, '{"type":"object"}'::jsonb, $3)`, ver, tpl, now)
	// 必須の届出（販売）。提出がない → 未了
	mustExec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, target_kinds, required, status, created_at)
VALUES ($1, $2, '販売届', $3, '{shop}', true, 'published', $4)`, docReq, fy, ver, now)
	// 任意のアンケート → 対象外
	mustExec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, target_kinds, required, status, created_at)
VALUES ($1, $2, '任意アンケート', $3, '{}', false, 'published', $4)`, surveyReq, fy, ver, now)
	// 展示だけの必須の届出 → 店は対象外
	mustExec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, target_kinds, required, status, created_at)
VALUES ($1, $2, '展示の届', $3, '{exhibit}', true, 'published', $4)`, exhibitReq, fy, ver, now)
	// 下書きの要件 → 対象外
	mustExec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, target_kinds, required, status, created_at)
VALUES ($1, $2, '下書きの誓約', $3, '{}', true, 'draft', $4)`, draftReq, fy, ver, now)
	// 構成員ごとの必須アンケート（対象は問わない）
	mustExec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, target_kinds, required, status, created_at, respondent_scope)
VALUES ($1, $2, '構成員アンケート', $3, '{}', true, 'published', $4, 'member')`, memberReq, fy, ver, now)

	r := tx.NewRunner(pool)
	s := pg.NewStore(r)
	svc := &app.Service{Store: s, Comments: s, Participations: pg.NewReviewers(r), Events: nopEvents{}, Now: func() time.Time { return now }}

	pending := func() []uuid.UUID {
		t.Helper()
		ids, err := svc.PendingRequired(ctx, shop)
		if err != nil {
			t.Fatal(err)
		}
		return ids
	}
	if !slices.Contains(pending(), docReq) {
		t.Fatalf("提出がない必須の届出が未了にならない")
	}
	// 構成員ごとの提出の行がまだなければ未了
	if !slices.Contains(pending(), memberReq) {
		t.Fatalf("行のない必須の構成員アンケートが未了にならない")
	}
	if slices.Contains(pending(), surveyReq) || slices.Contains(pending(), exhibitReq) || slices.Contains(pending(), draftReq) {
		t.Fatalf("対象外の要件が未了に入った: %v", pending())
	}

	// 届出を作って承認する
	subID, err := svc.Create(ctx, shop, docReq, nil)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(`UPDATE submission SET status = 'approved' WHERE id = $1`, subID)
	if slices.Contains(pending(), docReq) {
		t.Fatalf("承認済みの必須の届出が未了のまま")
	}

	// 構成員アンケート: 一人だけ承認、もう一人は未提出 → 未了
	m1, err := svc.Create(ctx, shop, memberReq, &p1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, shop, memberReq, &p2); err != nil {
		t.Fatal(err)
	}
	mustExec(`UPDATE submission SET status = 'approved' WHERE id = $1`, m1)
	if !slices.Contains(pending(), memberReq) {
		t.Fatalf("構成員の一人が承認されていないのに未了にならない")
	}
	mustExec(`UPDATE submission SET status = 'approved' WHERE requirement_id = $1`, memberReq)
	if slices.Contains(pending(), memberReq) {
		t.Fatalf("全員承認済みなのに未了のまま")
	}
}
