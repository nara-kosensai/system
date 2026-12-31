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
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// アンケートの絞り込みと権限（11-FR-76）・台帳の値（11-FR-03）・構成員の役割（11-FR-72）の問い合わせ。
func TestSurveyDepartmentFilterAndPrefillQueries(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	staff, rep, performer := uuid.New(), uuid.New(), uuid.New()
	for _, p := range []uuid.UUID{staff, rep, performer} {
		mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, $2, $3, 'student')`,
			p, p.String()+"@example.invalid", "人"+p.String()[:4])
	}
	mustExec(`UPDATE person SET display_name = '田中' WHERE id = $1`, rep)
	mustExec(`UPDATE person SET display_name = '佐藤' WHERE id = $1`, performer)
	fy, org, org2 := uuid.New(), uuid.New(), uuid.New()
	deptA, deptB := uuid.New(), uuid.New()
	mustExec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 993, '絞り込みテスト年度', true)`, fy)
	mustExec(`INSERT INTO department (id, name) VALUES ($1, '模擬店部'), ($2, '展示部')`, deptA, deptB)
	mustExec(`INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position) VALUES ($1, $2, $3, $4, 'member')`,
		uuid.New(), staff, fy, deptA)
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体X', 'club'), ($2, '団体Y', 'club')`, org, org2)
	partA, partB := uuid.New(), uuid.New()
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, owner_department_id)
VALUES ($1, $2, $3, 'shop', '店A', $4), ($5, $6, $3, 'shop', '店B', $7)`, partA, org, fy, deptA, partB, org2, deptB)
	mustExec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'representative'), ($4, $2, $5, 'performer'), ($6, $2, $3, 'cook')`,
		uuid.New(), partA, rep, uuid.New(), performer, uuid.New())
	tpl, ver, req := uuid.New(), uuid.New(), uuid.New()
	mustExec(`INSERT INTO form_template (id, name, kind, created_at) VALUES ($1, '調査', 'form', $2)`, tpl, now)
	mustExec(`INSERT INTO form_version (id, template_id, number, schema, published_at) VALUES ($1, $2, 1, '{"type":"object"}'::jsonb, $3)`, ver, tpl, now)
	mustExec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, due_at, status, created_at, respondent_scope, respondent_roles)
VALUES ($1, $2, '調査', $3, false, $4, 'published', $5, 'member', ARRAY['performer'])`, req, fy, ver, now.Add(time.Hour), now)

	st := pg.NewStore(tx.NewRunner(pool))
	rv := pg.NewReviewers(tx.NewRunner(pool))
	// 部門 A の店と、部門 B の店に、それぞれ承認済みの回答を一つずつ
	for _, part := range []uuid.UUID{partA, partB} {
		id := uuid.New()
		if err := st.Create(ctx, app.Submission{ID: id, ParticipationID: part, RequirementID: req, RespondentID: &rep,
			Status: domain.StatusApproved, Version: 1, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}

	// 所管部門のスタッフだけが、要件の回答の所管部門（11-FR-76）
	if ok, err := st.IsOwnerDeptOfRequirement(ctx, req, staff); err != nil || !ok {
		t.Fatalf("所管部門のスタッフが所管でないと判定: %v %v", ok, err)
	}
	if ok, err := st.IsOwnerDeptOfRequirement(ctx, req, rep); err != nil || ok {
		t.Fatalf("所管部門でない人を所管と判定: %v %v", ok, err)
	}

	// 所管部門で絞る
	rows, err := st.Responses(ctx, req, app.ResponseFilter{OwnerDepartmentID: deptA.String()})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ParticipationName != "店A" {
		t.Fatalf("所管部門の絞り込み = %+v", rows)
	}
	all, err := st.Responses(ctx, req, app.ResponseFilter{})
	if err != nil || len(all) != 2 {
		t.Fatalf("絞り込みなし = %+v %v", all, err)
	}

	// 台帳の値（代表者は代表者の所属の人、構成員は所属の全員を読点で。x-prefill）
	vals, err := st.PrefillValues(ctx, partA)
	if err != nil {
		t.Fatal(err)
	}
	if vals["organization.name"] != "団体X" || vals["participation.name"] != "店A" || vals["representative.name"] != "田中" {
		t.Fatalf("台帳の値 = %v", vals)
	}
	if vals["members.names"] != "佐藤、田中" {
		t.Fatalf("構成員の名前 = %q", vals["members.names"])
	}

	// 構成員の役割で絞る（出演者全員。11-FR-72）。役割がなければ全員
	performers, err := rv.MemberPersons(ctx, partA, []string{"performer"})
	if err != nil || len(performers) != 1 || performers[0] != performer {
		t.Fatalf("performer の構成員 = %v %v", performers, err)
	}
	everyone, err := rv.MemberPersons(ctx, partA, nil)
	if err != nil || len(everyone) != 2 {
		t.Fatalf("役割なしは全員のはず: %v %v", everyone, err)
	}
	// 対象の役割は、公開済みの要件の対象として参加に返る
	targets, err := st.PublishedTargets(ctx, partA)
	if err != nil || len(targets) != 1 || len(targets[0].RespondentRoles) != 1 || targets[0].RespondentRoles[0] != "performer" {
		t.Fatalf("対象の役割 = %+v %v", targets, err)
	}
}
