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

// 提出の往復: 作る → 下書きを保存 → 古い版での保存は衝突 → 提出して改訂を読む（11-FR-20・21・24）。
func TestSubmissionRoundTrip(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)

	var personID, fyID, orgID, partID, tplID, verID, reqID uuid.UUID
	personID, fyID, orgID, partID, tplID, verID, reqID = uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'sub-test@example.invalid', '提出者', 'teacher')`, personID)
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 990, 'テスト年度')`, fyID)
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, 'テスト団体', 'club')`, orgID)
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', '模擬店')`, partID, orgID, fyID)
	mustExec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, '販売届', $2)`, tplID, now)
	mustExec(`INSERT INTO form_version (id, template_id, number, schema, published_at) VALUES ($1, $2, 1, $3::jsonb, $4)`,
		verID, tplID, `{"type":"object","required":["name"]}`, now)
	due := now.Add(24 * time.Hour)
	mustExec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, due_at, status, created_at)
VALUES ($1, $2, '販売届', $3, true, $4, 'published', $5)`, reqID, fyID, verID, due, now)
	mustExec(`INSERT INTO reviewer_role (key, name) VALUES ('department_staff', '所管部門のスタッフ') ON CONFLICT DO NOTHING`)
	mustExec(`INSERT INTO review_stage (requirement_id, position, role, pass_rule, deadline_business_days) VALUES ($1, 1, 'department_staff', 'one', 3)`, reqID)

	s := pg.NewStore(tx.NewRunner(pool))
	svc := &app.Service{Store: s, Files: nil, Events: nopEvents{}, Now: func() time.Time { return now }}
	subID, err := svc.Create(ctx, partID, reqID, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, subID)
	if err != nil || got.Status != domain.StatusNotStarted || got.Version != 1 {
		t.Fatalf("未着手の提出: %+v %v", got, err)
	}
	rules, err := s.Rules(ctx, reqID)
	if err != nil || !rules.Published || rules.LatePolicy != domain.LatePolicyReject || rules.DueAt == nil {
		t.Fatalf("要件の設定: %+v %v", rules, err)
	}

	draft, err := svc.SaveDraft(ctx, personID, subID, 1, json.RawMessage(`{"name":"模擬店"}`), nil)
	if err != nil || draft.Status != domain.StatusDraft || draft.Version != 2 {
		t.Fatalf("下書き: %+v %v", draft, err)
	}
	if _, err := svc.SaveDraft(ctx, personID, subID, 1, json.RawMessage(`{"name":"別"}`), nil); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("古い版の保存が衝突しなかった: %v", err)
	}

	sub, err := svc.Submit(ctx, personID, subID, 2)
	if err != nil || sub.Status != domain.StatusSubmitted || sub.Late || sub.SubmittedAt == nil {
		t.Fatalf("提出: %+v %v", sub, err)
	}
	revs, err := svc.Revisions(ctx, subID)
	if err != nil || len(revs) != 1 || revs[0].Number != 1 || !sameJSON(revs[0].Data, `{"name":"模擬店"}`) {
		t.Fatalf("改訂: %+v %v", revs, err)
	}
	if _, err := s.Get(ctx, uuid.New()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("ない提出: %v", err)
	}
}

type nopEvents struct{}

func (nopEvents) Publish(context.Context, string, uuid.UUID, any) error { return nil }

// sameJSON は、二つの JSON が同じ内容かを返す（jsonb は空白を整えて返すため）。
func sameJSON(got json.RawMessage, want string) bool {
	var a, b any
	if json.Unmarshal(got, &a) != nil || json.Unmarshal([]byte(want), &b) != nil {
		return false
	}
	ga, _ := json.Marshal(a)
	gb, _ := json.Marshal(b)
	return string(ga) == string(gb)
}

// 担当の読み取り: 担当教員は参加ごと、ほかの役割は年度の役割表（11-FR-33）。
func TestReviewersAssignees(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	var personID, fyID, orgID, partID uuid.UUID
	personID, fyID, orgID, partID = uuid.New(), uuid.New(), uuid.New(), uuid.New()
	other := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'rev-test@example.invalid', '審査者', 'teacher')`, personID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'rev-other@example.invalid', '他', 'teacher')`, other); err != nil {
		t.Fatal(err)
	}
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 991, 'テスト年度2')`, fyID)
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体2', 'club')`, orgID)
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', '店2')`, partID, orgID, fyID)

	rv := pg.NewReviewers(tx.NewRunner(pool))
	// 担当教員は参加ごと、所管は年度の役割表（11-FR-33）
	mustExec(`INSERT INTO participation_advisor (participation_id, person_id, fiscal_year_id) VALUES ($1, $2, $3)`, partID, personID, fyID)
	mustExec(`INSERT INTO reviewer_role (key, name) VALUES ('department_staff', '所管部門のスタッフ') ON CONFLICT DO NOTHING`)
	mustExec(`INSERT INTO role_assignment (fiscal_year_id, role, person_id) VALUES ($1, 'department_staff', $2)`, fyID, other)
	if got, err := rv.Assignees(ctx, partID, "supervising_teacher"); err != nil || len(got) != 1 || got[0] != personID {
		t.Fatalf("参加の担当教員: %v %v", got, err)
	}
	if got, err := rv.Assignees(ctx, partID, "department_staff"); err != nil || len(got) != 1 || got[0] != other {
		t.Fatalf("年度の役割表の担当: %v %v", got, err)
	}
	if got, err := rv.ListRoleAssignments(ctx, fyID, "department_staff"); err != nil || len(got) != 1 || got[0].ID != other || got[0].DisplayName == "" {
		t.Fatalf("役割表の読み取り: %v %v", got, err)
	}
	if got, err := rv.Assignees(ctx, partID, "officer"); err != nil || len(got) != 0 {
		t.Fatalf("役割表にない役割: %v %v", got, err)
	}
}

// 添付の逆引き: 下書きと改訂の添付からファイルを探せる（11-FR-53）。
func TestSubmissionsWithFile(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	personID, fyID, orgID, partID, tplID, verID, reqID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'attach-test@example.invalid', '添付', 'teacher')`, personID)
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 989, 'テスト年度')`, fyID)
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, 'テスト団体', 'club')`, orgID)
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', '模擬店')`, partID, orgID, fyID)
	mustExec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, '販売届', $2)`, tplID, now)
	mustExec(`INSERT INTO form_version (id, template_id, number, schema, published_at) VALUES ($1, $2, 1, $3::jsonb, $4)`,
		verID, tplID, `{"type":"object"}`, now)
	mustExec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, due_at, status, created_at)
VALUES ($1, $2, '販売届', $3, true, $4, 'published', $5)`, reqID, fyID, verID, now.Add(time.Hour), now)

	s := pg.NewStore(tx.NewRunner(pool))
	draftFile, revFile, none := uuid.New(), uuid.New(), uuid.New()
	subID := uuid.New()
	if err := s.Create(ctx, app.Submission{ID: subID, ParticipationID: partID, RequirementID: reqID, Status: domain.StatusDraft,
		Draft: json.RawMessage(`{}`), DraftFileIDs: []uuid.UUID{draftFile}, Version: 1, UpdatedAt: now, StageStartedAt: &now}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddRevision(ctx, app.Revision{ID: uuid.New(), SubmissionID: subID, Number: 1, Data: json.RawMessage(`{}`),
		FileIDs: []uuid.UUID{revFile}, SubmittedBy: personID, SubmittedAt: now}); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[uuid.UUID]int{draftFile: 1, revFile: 1, none: 0} {
		ids, err := s.SubmissionsWithFile(ctx, file)
		if err != nil || len(ids) != want || (want == 1 && ids[0] != subID) {
			t.Fatalf("添付の逆引き %s: %v %v（want %d）", file, ids, err, want)
		}
	}
}
