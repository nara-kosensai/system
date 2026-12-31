package app

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// fakeBoard は Board の記憶実装（年度の材料と、ジョブの記録）。
type fakeBoard struct {
	Matches []ConditionMatch
	staff   map[uuid.UUID]bool
	cols    []MatrixRequirement
	parts   []MatrixParticipation
	subs    []MatrixSubmission
	scope   map[uuid.UUID]ReviewScope // 人 → 審査の材料
	jobs    map[uuid.UUID]BulkJob
	reqSub  []RequirementSubmission
}

func newFakeBoard() *fakeBoard {
	return &fakeBoard{staff: map[uuid.UUID]bool{}, scope: map[uuid.UUID]ReviewScope{}, jobs: map[uuid.UUID]BulkJob{}}
}

func (b *fakeBoard) IsStaff(_ context.Context, p, _ uuid.UUID) (bool, error) { return b.staff[p], nil }
func (b *fakeBoard) MatrixColumns(_ context.Context, _ uuid.UUID, _ MatrixFilter) ([]MatrixRequirement, error) {
	return b.cols, nil
}

// ConditionMatches は fakeBoard の一致の組（対象の条件の判定。Matches を入れたときだけ）。
func (b *fakeBoard) ConditionMatches(_ context.Context, _ uuid.UUID) ([]ConditionMatch, error) {
	return b.Matches, nil
}
func (b *fakeBoard) MatrixParticipations(_ context.Context, _ uuid.UUID, _ MatrixFilter) ([]MatrixParticipation, error) {
	return b.parts, nil
}
func (b *fakeBoard) MatrixSubmissions(_ context.Context, _ uuid.UUID) ([]MatrixSubmission, error) {
	return b.subs, nil
}
func (b *fakeBoard) ReviewScope(_ context.Context, _, p uuid.UUID) (ReviewScope, error) {
	if sc, ok := b.scope[p]; ok {
		return sc, nil
	}
	return ReviewScope{Roles: map[string]bool{}, Teaching: map[uuid.UUID]bool{}, Member: map[uuid.UUID]bool{}}, nil
}
func (b *fakeBoard) RequirementSubmissions(_ context.Context, _ uuid.UUID) ([]RequirementSubmission, error) {
	return b.reqSub, nil
}
func (b *fakeBoard) CreateJob(_ context.Context, j BulkJob) error { b.jobs[j.ID] = j; return nil }
func (b *fakeBoard) FinishJob(_ context.Context, j BulkJob) error { b.jobs[j.ID] = j; return nil }
func (b *fakeBoard) Job(_ context.Context, id uuid.UUID) (BulkJob, error) {
	j, ok := b.jobs[id]
	if !ok {
		return BulkJob{}, domain.ErrNotFound
	}
	return j, nil
}

// oneReviewers は担当（役割の一人）を持つ Reviewers。skip の参加だけ担当がいない。
type oneReviewers struct {
	assignee uuid.UUID
	skip     uuid.UUID
}

func (c oneReviewers) Assignees(_ context.Context, part uuid.UUID, _ string) ([]uuid.UUID, error) {
	if part == c.skip {
		return nil, nil
	}
	return []uuid.UUID{c.assignee}, nil
}

func TestSubmissionMatrixCellsAndHeaders(t *testing.T) {
	ctx := context.Background()
	staff := uuid.New()
	b := newFakeBoard()
	b.staff[staff] = true
	req1, req2 := uuid.New(), uuid.New()
	p1, p2 := uuid.New(), uuid.New()
	b.cols = []MatrixRequirement{{ID: req1, Name: "販売届"}, {ID: req2, Name: "食品", TargetKinds: []string{"shop"}}}
	b.parts = []MatrixParticipation{{ID: p1, Kind: "shop", OrganizationName: "A団体"}, {ID: p2, Kind: "exhibit", OrganizationName: "B団体"}}
	// p1 の販売届は提出済みで、今の段の役割を持つ。食品は member 扱いで二人分（承認・下書き）
	b.subs = []MatrixSubmission{
		{ID: uuid.New(), ParticipationID: p1, RequirementID: req1, Status: domain.StatusSubmitted, StageRole: "department_staff"},
		{ID: uuid.New(), ParticipationID: p1, RequirementID: req2, Status: domain.StatusApproved},
		{ID: uuid.New(), ParticipationID: p1, RequirementID: req2, Status: domain.StatusDraft},
		// p2 は member 所属の参加で、同じ段の提出（審査できない）。食品は対象外
		{ID: uuid.New(), ParticipationID: p2, RequirementID: req1, Status: domain.StatusSubmitted, StageRole: "department_staff", Late: true},
	}
	b.scope[staff] = ReviewScope{Roles: map[string]bool{"department_staff": true}, Teaching: map[uuid.UUID]bool{}, Member: map[uuid.UUID]bool{p2: true}}
	svc := &Service{Board: b}
	v := Viewer{PersonID: staff}

	m, err := svc.SubmissionMatrix(ctx, v, uuid.New(), MatrixFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Rows) != 2 || len(m.Rows[0].Cells) != 2 {
		t.Fatalf("行と列の数: %+v", m.Rows)
	}
	c11, c12 := m.Rows[0].Cells[0], m.Rows[0].Cells[1]
	if c11.Status != domain.StatusSubmitted || !c11.Reviewable || c11.SubmissionID == nil {
		t.Errorf("p1 の販売届: %+v", c11)
	}
	if c12.Status != domain.StatusDraft || c12.Reviewable || c12.SubmissionID != nil {
		t.Errorf("p1 の食品（member 扱いの集計は下書きが一番遅い）: %+v", c12)
	}
	c21, c22 := m.Rows[1].Cells[0], m.Rows[1].Cells[1]
	// 11-FR-32（利益相反の除外）は廃止。所属の団体でも、段の担当なら審査できる
	if c21.Status != domain.StatusSubmitted || !c21.Reviewable || !c21.Late {
		t.Errorf("p2 は所属の団体でも段の担当なら審査できる: %+v", c21)
	}
	if c22.Status != domain.CellNotApplicable {
		t.Errorf("対象外: %+v", c22)
	}
	// 見出し: 販売届は対象 2（p2 は提出済み）、食品は対象 1（p1 だけ）
	if m.Requirements[0].Targets != 2 || m.Requirements[0].Approved != 0 || m.Requirements[1].Targets != 1 {
		t.Errorf("見出しの件数: %+v", m.Requirements)
	}

	// cellStatus で絞ると、その状態のセルを持つ行だけ残り、見出しは残った行から数える
	m, err = svc.SubmissionMatrix(ctx, v, uuid.New(), MatrixFilter{CellStatus: domain.CellNotApplicable})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Rows) != 1 || m.Rows[0].Participation.ID != p2 || m.Requirements[0].Targets != 1 || m.Requirements[1].Targets != 0 {
		t.Errorf("cellStatus の絞り込み: rows=%d req=%+v", len(m.Rows), m.Requirements)
	}
}

func TestSubmissionMatrixNeedsStaff(t *testing.T) {
	b := newFakeBoard()
	svc := &Service{Board: b}
	if _, err := svc.SubmissionMatrix(context.Background(), Viewer{PersonID: uuid.New()}, uuid.New(), MatrixFilter{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("スタッフでない人に 404 でない: %v", err)
	}
	if _, err := svc.SubmissionMatrix(context.Background(), Viewer{PersonID: uuid.New(), IsAdmin: true}, uuid.New(), MatrixFilter{}); err != nil {
		t.Fatalf("管理者は見られる: %v", err)
	}
}

func TestBulkApproveReportsEachItem(t *testing.T) {
	ctx := context.Background()
	f := setup(t, baseRules())
	actor := uuid.New()
	f.store.stages = []Stage{{Position: 1, Role: "department_staff", PassRule: "one"}}
	partA, partB, partC := uuid.New(), uuid.New(), uuid.New()
	f.svc.Reviewers = oneReviewers{assignee: actor, skip: partB}
	b := newFakeBoard()
	b.staff[actor] = true
	f.svc.Board = b

	var ids []uuid.UUID
	for _, part := range []uuid.UUID{partA, partB, partC} {
		id := uuid.New()
		f.store.subs[id] = Submission{ID: id, ParticipationID: part, RequirementID: f.store.rules.RequirementID,
			Status: domain.StatusReviewing, CurrentStage: 1, Version: 1}
		f.store.revs[id] = []Revision{{ID: uuid.New(), SubmissionID: id, Number: 1}}
		ids = append(ids, id)
	}
	// 一件だけ今の段の担当でない参加。ほかは承認される
	typeOf := func(err error) string {
		if errors.Is(err, domain.ErrReviewNotAllowed) {
			return "review-not-allowed"
		}
		return "other"
	}
	res, err := f.svc.BulkApprove(ctx, Viewer{PersonID: actor}, ids, typeOf)
	if err != nil {
		t.Fatal(err)
	}
	if res.Approved != 2 || res.Failed != 1 || len(res.Items) != 3 {
		t.Fatalf("件数: %+v", res)
	}
	if res.Items[1].SubmissionID != ids[1] || res.Items[1].OK || res.Items[1].Error != "review-not-allowed" {
		t.Errorf("担当でない一件が理由つきで失敗していない: %+v", res.Items[1])
	}
	if f.store.subs[ids[0]].Status != domain.StatusApproved || f.store.subs[ids[1]].Status != domain.StatusReviewing ||
		f.store.subs[ids[2]].Status != domain.StatusApproved {
		t.Errorf("承認の結果: %v %v %v", f.store.subs[ids[0]].Status, f.store.subs[ids[1]].Status, f.store.subs[ids[2]].Status)
	}
	job, err := f.svc.BulkJobOf(ctx, Viewer{PersonID: actor}, res.JobID)
	if err != nil || job.State != "done" || job.FinishedAt == nil || job.Kind != BulkJobKindApprove {
		t.Fatalf("ジョブ: %+v %v", job, err)
	}
	if _, err := f.svc.BulkJobOf(ctx, Viewer{PersonID: uuid.New()}, res.JobID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("依頼した人以外に 404 でない: %v", err)
	}
	if _, err := f.svc.BulkJobOf(ctx, Viewer{PersonID: uuid.New(), IsAdmin: true}, res.JobID); err != nil {
		t.Errorf("管理者は読める: %v", err)
	}
}

func TestBulkApproveNonStaffFailsEveryItem(t *testing.T) {
	ctx := context.Background()
	f := setup(t, baseRules())
	f.svc.Board = newFakeBoard()
	id := uuid.New()
	f.store.subs[id] = Submission{ID: id, RequirementID: f.store.rules.RequirementID, Status: domain.StatusReviewing, Version: 1}
	res, err := f.svc.BulkApprove(ctx, Viewer{PersonID: uuid.New()}, []uuid.UUID{id, id}, func(error) string { return "not-found" })
	if err != nil {
		t.Fatal(err)
	}
	if res.Approved != 0 || res.Failed != 1 || len(res.Items) != 1 || res.Items[0].Error != "not-found" {
		t.Fatalf("スタッフでない人の一括承認: %+v", res)
	}
}

func TestBulkApproveSizeLimits(t *testing.T) {
	f := setup(t, baseRules())
	f.svc.Board = newFakeBoard()
	typeOf := func(error) string { return "" }
	if _, err := f.svc.BulkApprove(context.Background(), Viewer{}, nil, typeOf); !errors.Is(err, ErrBulkSize) {
		t.Errorf("0 件: %v", err)
	}
	many := make([]uuid.UUID, MaxBulkApprove+1)
	for i := range many {
		many[i] = uuid.New()
	}
	if _, err := f.svc.BulkApprove(context.Background(), Viewer{}, many, typeOf); !errors.Is(err, ErrBulkSize) {
		t.Errorf("501 件: %v", err)
	}
}
