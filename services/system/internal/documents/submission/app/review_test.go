package app

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// fakeReviewers は担当を記憶する。
type fakeReviewers struct {
	assignees map[string][]uuid.UUID // role → 担当
}

func (f fakeReviewers) Assignees(_ context.Context, _ uuid.UUID, role string) ([]uuid.UUID, error) {
	return f.assignees[role], nil
}

// reviewFixture は二段（所管の一人・主事の一人）の審査を持つ提出を作る。
func reviewFixture(t *testing.T) (*fixture, uuid.UUID, uuid.UUID) {
	t.Helper()
	staff, officer := uuid.New(), uuid.New()
	f := setup(t, baseRules())
	f.store.stages = []Stage{
		{Position: 1, Role: "department_staff", PassRule: "one"},
		{Position: 2, Role: "officer", PassRule: "one"},
	}
	f.svc.Reviewers = fakeReviewers{
		assignees: map[string][]uuid.UUID{"department_staff": {staff}, "officer": {officer}},
	}
	ctx := context.Background()
	if _, err := f.svc.SaveDraft(ctx, f.actor, f.sub, 1, json.RawMessage(`{"name":"模擬店"}`), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Submit(ctx, f.actor, f.sub, 2); err != nil {
		t.Fatal(err)
	}
	return f, staff, officer
}

func TestReviewRunsThroughStagesToApproval(t *testing.T) {
	ctx := context.Background()
	f, staff, officer := reviewFixture(t)
	cur := f.store.subs[f.sub]

	s, err := f.svc.StartReview(ctx, staff, f.sub, cur.Version)
	if err != nil || s.Status != domain.StatusReviewing || s.CurrentStage != 1 {
		t.Fatalf("審査を開く: %+v %v", s, err)
	}
	s, err = f.svc.Decide(ctx, staff, f.sub, s.Version, domain.DecisionApprove, "")
	if err != nil || s.Status != domain.StatusReviewing || s.CurrentStage != 2 {
		t.Fatalf("段を通して次の段へ: %+v %v", s, err)
	}
	s, err = f.svc.Decide(ctx, officer, f.sub, s.Version, domain.DecisionApprove, "")
	if err != nil || s.Status != domain.StatusApproved || s.DecidedAt == nil {
		t.Fatalf("最後の段で承認済み: %+v %v", s, err)
	}
	if len(f.store.reviews) != 2 {
		t.Fatalf("判断が二つ記録されていない: %d", len(f.store.reviews))
	}
}

func TestReviewerRules(t *testing.T) {
	ctx := context.Background()
	f, staff, officer := reviewFixture(t)
	cur := f.store.subs[f.sub]

	if _, err := f.svc.StartReview(ctx, officer, f.sub, cur.Version); !errors.Is(err, domain.ErrReviewNotAllowed) {
		t.Fatalf("今の段の担当でない人が審査を開いた: %v", err)
	}
	s, err := f.svc.StartReview(ctx, staff, f.sub, cur.Version)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Decide(ctx, staff, f.sub, s.Version, domain.DecisionReturn, " "); !errors.Is(err, domain.ErrCommentRequired) {
		t.Fatalf("コメントのない差し戻しを通した: %v", err)
	}
	s, err = f.svc.Decide(ctx, staff, f.sub, s.Version, domain.DecisionReturn, "金額を直してください")
	if err != nil || s.Status != domain.StatusReturned || s.Reason != "金額を直してください" {
		t.Fatalf("差し戻し: %+v %v", s, err)
	}
	if _, err := f.svc.Decide(ctx, staff, f.sub, s.Version, domain.DecisionApprove, ""); !errors.Is(err, domain.ErrNotReviewing) {
		t.Fatalf("差し戻し後に判断を通した: %v", err)
	}
}

// 審査者が参加の所属（代表者など）でもあれば、今の段の担当として審査できる（利益相反は廃止）。
func TestReviewerWhoIsMemberCanApprove(t *testing.T) {
	ctx := context.Background()
	f, staff, _ := reviewFixture(t)
	cur := f.store.subs[f.sub]
	f.svc.Members = fakeMembers{{staff, cur.ParticipationID}: {"representative"}}

	s, err := f.svc.StartReview(ctx, staff, f.sub, cur.Version)
	if err != nil {
		t.Fatalf("所属の担当が審査を開けない: %v", err)
	}
	s, err = f.svc.Decide(ctx, staff, f.sub, s.Version, domain.DecisionApprove, "")
	if err != nil || s.CurrentStage != 2 {
		t.Fatalf("所属の担当が承認できない: %+v %v", s, err)
	}
}

// 段の開始時刻: 審査を開くと入り、次の段へ進むと入り直し、承認済みになると消える（11-FR-35）。
func TestStageStartedAtTracksStages(t *testing.T) {
	ctx := context.Background()
	f, staff, officer := reviewFixture(t)
	cur := f.store.subs[f.sub]
	s, err := f.svc.StartReview(ctx, staff, f.sub, cur.Version)
	if err != nil || s.StageStartedAt == nil {
		t.Fatalf("審査を開いたとき段の開始が入らない: %+v %v", s, err)
	}
	s, err = f.svc.Decide(ctx, staff, f.sub, s.Version, domain.DecisionApprove, "")
	if err != nil || s.StageStartedAt == nil || s.CurrentStage != 2 {
		t.Fatalf("次の段の開始: %+v %v", s, err)
	}
	s, err = f.svc.Decide(ctx, officer, f.sub, s.Version, domain.DecisionApprove, "")
	if err != nil || s.Status != domain.StatusApproved || s.StageStartedAt != nil {
		t.Fatalf("承認済みで段の開始が消えていない: %+v %v", s, err)
	}
}

// 審査者だけが書ける項目（11-FR-34）: 審査中に今の段の審査者が書き、判断に残して空に戻す。
// 担当でない人は書けず、団体の提出内容は変わらない。
func TestReviewerOnlyFields(t *testing.T) {
	ctx := context.Background()
	f, staff, officer := reviewFixture(t)
	cur := f.store.subs[f.sub]
	draftBefore := string(cur.Draft)

	if _, err := f.svc.SaveReviewerData(ctx, staff, f.sub, cur.Version, json.RawMessage(`{"fee":500}`)); !errors.Is(err, domain.ErrNotReviewing) {
		t.Fatalf("審査中でないのに書けた: %v", err)
	}
	s, err := f.svc.StartReview(ctx, staff, f.sub, cur.Version)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SaveReviewerData(ctx, officer, f.sub, s.Version, json.RawMessage(`{"fee":500}`)); !errors.Is(err, domain.ErrReviewNotAllowed) {
		t.Fatalf("今の段の審査者でない人が書けた: %v", err)
	}
	s, err = f.svc.SaveReviewerData(ctx, staff, f.sub, s.Version, json.RawMessage(`{"fee":500}`))
	if err != nil || string(s.ReviewerDraft) == "" || string(s.Draft) != draftBefore {
		t.Fatalf("審査者の項目を書く: %+v %v", s, err)
	}
	s, err = f.svc.Decide(ctx, staff, f.sub, s.Version, domain.DecisionApprove, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := f.store.reviews[0].ReviewerData; string(got) != `{"fee":500}` {
		t.Fatalf("判断に審査者の項目が残っていない: %s", got)
	}
	if string(s.ReviewerDraft) != `{}` {
		t.Fatalf("次の段のために審査者の下書きが空に戻っていない: %s", s.ReviewerDraft)
	}
	if string(s.Draft) != draftBefore {
		t.Fatalf("団体の提出内容が変わった")
	}
}

// fakeAssignments は担当の書き込みを記憶する。
type fakeAssignments struct{ roles map[string][]uuid.UUID }

func (f *fakeAssignments) ReplaceRoleAssignments(_ context.Context, _ uuid.UUID, role string, ids []uuid.UUID) error {
	if f.roles == nil {
		f.roles = map[string][]uuid.UUID{}
	}
	f.roles[role] = ids
	return nil
}

// 役割表には担当教員を載せない。所管などは載せられる（11-FR-33）。
func TestRoleTableRejectsSupervisingTeacher(t *testing.T) {
	ctx := context.Background()
	fa := &fakeAssignments{}
	svc := &Service{Assignments: fa}
	if err := svc.SetRoleAssignments(ctx, uuid.New(), "supervising_teacher", nil); !errors.Is(err, domain.ErrRoleInvalid) {
		t.Fatalf("担当教員を役割表に載せた: %v", err)
	}
	p := uuid.New()
	if err := svc.SetRoleAssignments(ctx, uuid.New(), "officer", []uuid.UUID{p}); err != nil || len(fa.roles["officer"]) != 1 {
		t.Fatalf("主事を役割表に載せられない: %v", err)
	}
}

func (f *fakeAssignments) ListRoleAssignments(context.Context, uuid.UUID, string) ([]Assignee, error) {
	return nil, nil
}
