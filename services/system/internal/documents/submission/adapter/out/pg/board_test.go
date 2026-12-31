package pg_test

import (
	"context"
	"encoding/json"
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

// 提出状況の表: 対象外・未着手（行なし）・member の集計・絞り込み・見出しの件数・スタッフの判定（SPEC-13）。
func TestSubmissionBoard(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	person := func(name string) uuid.UUID {
		id := uuid.New()
		mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, $2, $3, 'teacher')`, id, id.String()+"@board.example.invalid", name)
		return id
	}
	staff, staff2, outsider := person("スタッフ"), person("所管"), person("外の人")
	resp1, resp2 := person("構成員1"), person("構成員2")

	fy, dept, tpl, ver := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 980, 'ボード年度')`, fy)
	mustExec(`INSERT INTO department (id, name) VALUES ($1, '所管')`, dept)
	mustExec(`INSERT INTO reviewer_role (key, name) VALUES ('department_staff', '所管部門のスタッフ') ON CONFLICT DO NOTHING`)
	mustExec(`INSERT INTO role_assignment (fiscal_year_id, role, person_id) VALUES ($1, 'department_staff', $2)`, fy, staff)
	mustExec(`INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position) VALUES ($1, $2, $3, $4, 'member')`,
		uuid.New(), staff2, fy, dept)
	mustExec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, '届', $2)`, tpl, now)
	mustExec(`INSERT INTO form_version (id, template_id, number, schema, published_at) VALUES ($1, $2, 1, '{"type":"object"}'::jsonb, $3)`, ver, tpl, now)

	orgA, orgB := uuid.New(), uuid.New()
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, 'A団体', 'club'), ($2, 'B団体', 'club')`, orgA, orgB)
	partShop, partExh, partRej := uuid.New(), uuid.New(), uuid.New()
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, status, owner_department_id) VALUES
	  ($1, $2, $3, 'shop', '模擬店A', 'confirmed', $4),
	  ($5, $6, $3, 'exhibit', '展示B', 'applied', NULL),
	  ($7, $6, $3, 'shop', '却下', 'rejected', NULL)`, partShop, orgA, fy, dept, partExh, orgB, partRej)
	mustExec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'representative')`, uuid.New(), partShop, resp1)

	// 要件: 全部（締切 2 日後）・店だけ（締切 30 日後）・アンケート（member。締切なし）・下書きは列に出ない
	reqAll, reqShop, reqMember, reqDraft := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	due2, due30 := now.Add(48*time.Hour), now.Add(30*24*time.Hour)
	mustExec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, target_kinds, required, due_at, status, created_at) VALUES
	  ($1, $2, '販売届', $3, '{}', true, $4, 'published', $9),
	  ($5, $2, '食品', $3, '{shop}', false, $6, 'published', $9),
	  ($7, $2, '健康調査', $3, '{}', true, NULL, 'published', $9),
	  ($8, $2, '下書き', $3, '{}', true, NULL, 'draft', $9)`,
		reqAll, fy, ver, due2, reqShop, due30, reqMember, reqDraft, now)
	mustExec(`UPDATE requirement SET respondent_scope = 'member' WHERE id = $1`, reqMember)
	mustExec(`INSERT INTO reviewer_role (key, name) VALUES ('department_staff', '所管部門のスタッフ') ON CONFLICT DO NOTHING`)
	mustExec(`INSERT INTO review_stage (requirement_id, position, role, pass_rule, deadline_business_days) VALUES ($1, 1, 'department_staff', 'one', 1)`, reqAll)

	// 販売届: 提出済み（遅延）で、今の段は所管。改訂は二つ（最新の番号と中身を見る）
	subAll := uuid.New()
	mustExec(`INSERT INTO submission (id, participation_id, requirement_id, status, current_stage, late, version, updated_at)
	  VALUES ($1, $2, $3, 'submitted', 1, true, 1, $4)`, subAll, partShop, reqAll, now)
	revOld, revNew := uuid.New(), uuid.New()
	mustExec(`INSERT INTO revision (id, submission_id, number, data, submitted_by, submitted_at) VALUES
	  ($1, $2, 1, '{"name":"旧"}'::jsonb, $3, $4), ($5, $2, 2, '{"name":"模擬店","count":5}'::jsonb, $3, $4)`,
		revOld, subAll, resp1, now, revNew)
	// 食品: 構成員ごとの二人分（承認と下書き）。集計は下書き、提出の印は付かない
	mustExec(`INSERT INTO submission (id, participation_id, requirement_id, respondent_person_id, status, current_stage, version, updated_at) VALUES
	  ($1, $2, $3, $4, 'approved', 0, 1, $5), ($6, $2, $3, $7, 'draft', 0, 1, $5)`,
		uuid.New(), partShop, reqMember, resp1, now, uuid.New(), resp2)
	// 展示の食品は対象外。展示の販売届と健康調査は行がないので未着手

	runner := tx.NewRunner(pool)
	board := pg.NewBoard(runner)
	svc := &app.Service{Store: pg.NewStore(runner), Board: board, Now: func() time.Time { return now }}
	staffV := app.Viewer{PersonID: staff}

	// 権限: 役割表の担当だけ。所管の部門に所属しているだけの人・ほかの人は違う
	for _, c := range []struct {
		who  uuid.UUID
		want bool
	}{{staff, true}, {staff2, false}, {outsider, false}} {
		got, err := svc.IsStaff(ctx, c.who, fy)
		if err != nil || got != c.want {
			t.Errorf("IsStaff: got %v %v want %v", got, err, c.want)
		}
	}
	if _, err := svc.SubmissionMatrix(ctx, app.Viewer{PersonID: outsider}, fy, app.MatrixFilter{}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("スタッフでない人のマトリクス: %v", err)
	}

	// 列: 公開済みだけ、締切の順（なしは最後）。締切の近さで絞る
	cols, err := board.MatrixColumns(ctx, fy, app.MatrixFilter{})
	if err != nil || len(cols) != 3 || cols[0].ID != reqAll || cols[1].ID != reqShop || cols[2].ID != reqMember {
		t.Fatalf("列の順: %+v %v", cols, err)
	}
	soon := now.Add(7 * 24 * time.Hour)
	cols, err = board.MatrixColumns(ctx, fy, app.MatrixFilter{DueBefore: &soon})
	if err != nil || len(cols) != 1 || cols[0].ID != reqAll {
		t.Fatalf("締切の近さで絞った列: %+v %v", cols, err)
	}

	// 行: 却下を除き、団体名の順。種類と状態で絞る
	parts, err := board.MatrixParticipations(ctx, fy, app.MatrixFilter{})
	if err != nil || len(parts) != 2 || parts[0].ID != partShop || parts[1].ID != partExh {
		t.Fatalf("行: %+v %v", parts, err)
	}
	parts, _ = board.MatrixParticipations(ctx, fy, app.MatrixFilter{Kind: "shop"})
	if len(parts) != 1 || parts[0].ID != partShop {
		t.Errorf("種類で絞る: %+v", parts)
	}
	parts, _ = board.MatrixParticipations(ctx, fy, app.MatrixFilter{ParticipationStatus: "applied"})
	if len(parts) != 1 || parts[0].ID != partExh {
		t.Errorf("参加の状態で絞る: %+v", parts)
	}
	parts, _ = board.MatrixParticipations(ctx, fy, app.MatrixFilter{OwnerDepartmentID: &dept})
	if len(parts) != 1 || parts[0].ID != partShop {
		t.Errorf("所管部門で絞る: %+v", parts)
	}

	// マトリクス全体（サービス経由）
	m, err := svc.SubmissionMatrix(ctx, staffV, fy, app.MatrixFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Rows) != 2 {
		t.Fatalf("行の数: %d", len(m.Rows))
	}
	shop := m.Rows[0].Cells
	if shop[0].Status != domain.StatusSubmitted || !shop[0].Late || !shop[0].Reviewable || shop[0].SubmissionID == nil {
		t.Errorf("販売届（提出済み・遅延・審査できる）: %+v", shop[0])
	}
	if shop[1].Status != domain.StatusNotStarted || shop[1].SubmissionID != nil {
		t.Errorf("店だけの要件で行がない: %+v", shop[1])
	}
	if shop[2].Status != domain.StatusDraft || shop[2].SubmissionID != nil || shop[2].Reviewable {
		t.Errorf("member の集計（下書きが最も遅い）: %+v", shop[2])
	}
	exh := m.Rows[1].Cells
	if exh[0].Status != domain.StatusNotStarted || exh[1].Status != domain.CellNotApplicable || exh[2].Status != domain.StatusNotStarted {
		t.Errorf("展示の行（未着手・対象外・未着手）: %+v", exh)
	}
	// 見出し: 販売届は対象 2（承認 0）、食品は対象 1、健康調査は対象 2
	if m.Requirements[0].Targets != 2 || m.Requirements[0].Approved != 0 || m.Requirements[1].Targets != 1 || m.Requirements[2].Targets != 2 {
		t.Errorf("見出しの件数: %+v", m.Requirements)
	}
	// セルの状態で絞る: 対象外を持つ行は展示だけ
	m, err = svc.SubmissionMatrix(ctx, staffV, fy, app.MatrixFilter{CellStatus: domain.CellNotApplicable})
	if err != nil || len(m.Rows) != 1 || m.Rows[0].Participation.ID != partExh {
		t.Errorf("cellStatus の絞り込み: %+v %v", m.Rows, err)
	}

	// 締切の近さ（7 日）で列を絞るとマトリクスの列も減る
	m, err = svc.SubmissionMatrix(ctx, staffV, fy, app.MatrixFilter{DueBefore: &soon})
	if err != nil || len(m.Requirements) != 1 || len(m.Rows[0].Cells) != 1 {
		t.Errorf("締切の近さの絞り込み: %+v %v", m.Requirements, err)
	}

	// 要件の表: 最新の改訂の中身と番号、審査できるか
	rows, err := svc.RequirementSubmissionsTable(ctx, staffV, reqAll)
	if err != nil || len(rows) != 1 {
		t.Fatalf("要件の表: %+v %v", rows, err)
	}
	if rows[0].RevisionNumber == nil || *rows[0].RevisionNumber != 2 || !rows[0].Reviewable {
		t.Errorf("最新の改訂と審査: %+v", rows[0])
	}
	var data map[string]any
	if err := json.Unmarshal(rows[0].Data, &data); err != nil || data["count"] != float64(5) {
		t.Errorf("最新の改訂の中身: %s %v", rows[0].Data, err)
	}
	if _, err := svc.RequirementSubmissionsTable(ctx, app.Viewer{PersonID: outsider}, reqAll); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("スタッフでない人の要件の表: %v", err)
	}

	// 一括操作のジョブ: 作る・終える・読む
	job := app.BulkJob{ID: uuid.New(), Kind: app.BulkJobKindApprove, Params: json.RawMessage(`{"submissionIds":[]}`),
		RequestedBy: staff, State: "running", CreatedAt: now}
	if err := board.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	fin := now.Add(time.Second)
	job.State, job.Result, job.FinishedAt = "done", json.RawMessage(`{"approved":0,"failed":0,"items":[]}`), &fin
	if err := board.FinishJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	got, err := board.Job(ctx, job.ID)
	if err != nil || got.State != "done" || got.RequestedBy != staff || got.FinishedAt == nil || len(got.Result) == 0 {
		t.Errorf("ジョブの読み直し: %+v %v", got, err)
	}
	if _, err := board.Job(ctx, uuid.New()); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("ないジョブ: %v", err)
	}
}
