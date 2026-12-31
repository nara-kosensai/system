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

// 参加と構成員を、公開のあとで足しても、同期で提出が作られる（11-FR-13・72）。作ってあるものは作らない。
func TestSyncParticipationFollowsLateParticipationsAndMembers(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	fy, org, org2, tpl, ver := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	reqStage, reqShop, reqSurvey, reqDraft := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	stage, rejected, p1, p2, p3 := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 994, 'テスト年度5')`, fy)
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体D', 'club'), ($2, '団体E', 'club')`, org, org2)
	mustExec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, '届', $2)`, tpl, now)
	mustExec(`INSERT INTO form_version (id, template_id, number, schema, published_at) VALUES ($1, $2, 1, '{"type":"object"}'::jsonb, $3)`, ver, tpl, now)
	// 公開済み: 対象が舞台（participation）、対象が店（対象外）、構成員ごと（対象の種類は問わない）
	mustExec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, target_kinds, required, status, created_at, respondent_scope)
VALUES ($1, $2, '舞台届', $3, '{stage}', true, 'published', $4, 'participation'),
($5, $2, '店届', $3, '{shop}', true, 'published', $4, 'participation'),
($6, $2, '出演者アンケート', $3, '{}', false, 'published', $4, 'member'),
($7, $2, '未公開の届', $3, '{stage}', true, 'draft', $4, 'participation')`,
		reqStage, fy, ver, now, reqShop, reqSurvey, reqDraft)
	// 公開のあとにできた舞台（対象）と、却下された舞台
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'stage', 'ステージ')`, stage, org, fy)
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, status) VALUES ($1, $2, $3, 'stage', '却下', 'rejected')`, rejected, org2, fy)
	mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'sy1@example.invalid', '出演者1', 'student'), ($2, 'sy2@example.invalid', '出演者2', 'student'), ($3, 'sy3@example.invalid', '出演者3', 'student')`, p1, p2, p3)
	mustExec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'performer'), ($4, $2, $5, 'performer')`, uuid.New(), stage, p1, uuid.New(), p2)

	r := tx.NewRunner(pool)
	s := pg.NewStore(r)
	svc := &app.Service{Store: s, Comments: s, Participations: pg.NewReviewers(r), Events: nopEvents{}, Now: func() time.Time { return now }}

	// 舞台の届（1）と、構成員ごとのアンケート（2）。店の届・未公開・却下された参加は作らない
	n, err := svc.SyncParticipation(ctx, stage)
	if err != nil || n != 3 {
		t.Fatalf("参加の同期: %d %v", n, err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM submission WHERE participation_id = $1`, stage).Scan(&count); err != nil || count != 3 {
		t.Fatalf("舞台の提出の数: %d %v", count, err)
	}
	if n, err := svc.SyncParticipation(ctx, stage); err != nil || n != 0 {
		t.Fatalf("二度目の同期は作らない: %d %v", n, err)
	}
	if n, err := svc.SyncParticipation(ctx, rejected); err != nil || n != 0 {
		t.Fatalf("却下された参加に作った: %d %v", n, err)
	}

	// あとから加わった構成員に、構成員ごとの提出が一つ付く
	mustExec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'performer')`, uuid.New(), stage, p3)
	if n, err := svc.SyncParticipation(ctx, stage); err != nil || n != 1 {
		t.Fatalf("追加の構成員の提出: %d %v", n, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM submission WHERE participation_id = $1 AND requirement_id = $2 AND respondent_person_id = $3`, stage, reqSurvey, p3).Scan(&count); err != nil || count != 1 {
		t.Fatalf("追加の構成員の行: %d %v", count, err)
	}
	// 未公開の要件は、公開されるまで作らない
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM submission WHERE requirement_id = $1`, reqDraft).Scan(&count); err != nil || count != 0 {
		t.Fatalf("未公開の要件に提出を作った: %d %v", count, err)
	}
}
