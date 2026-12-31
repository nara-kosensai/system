package app

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// fakeMembers は人と参加ごとの役割を持つ（Members の記憶実装）。
type fakeMembers map[[2]uuid.UUID][]string

func (f fakeMembers) MemberRoles(_ context.Context, person, part uuid.UUID) ([]string, error) {
	return f[[2]uuid.UUID{person, part}], nil
}

// accessFixture は閲覧の判定の材料をそろえる。提出は一つ。
type accessFixture struct {
	svc     *Service
	store   *memStore
	sub     Submission
	part    uuid.UUID
	now     time.Time
	members fakeMembers
}

func newAccessFixture(t *testing.T, rules Rules) *accessFixture {
	t.Helper()
	f := &accessFixture{now: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC), part: uuid.New(), members: fakeMembers{}}
	f.store = newMemStore(rules)
	f.svc = &Service{Store: f.store, Files: memFiles{}, Events: &recorder{}, Comments: &memComments{}, Reviewers: fakeReviewers{assignees: map[string][]uuid.UUID{}}, Members: f.members,
		Now: func() time.Time { return f.now }}
	f.sub = Submission{ID: uuid.New(), ParticipationID: f.part, RequirementID: rules.RequirementID, Status: domain.StatusDraft, Version: 1}
	f.store.subs[f.sub.ID] = f.sub
	return f
}

func accessRules() Rules {
	return Rules{RequirementID: uuid.New(), Published: true, Schema: json.RawMessage(schemaJSON), LatePolicy: domain.LatePolicyReject,
		SubmitterRoles: []string{"representative"}}
}

// 管理者は全部、所属の役割で提出できる人は読んで書ける、ほかの所属は読むだけ、所属でない人は見えない（11-FR-72）。
func TestAccess(t *testing.T) {
	ctx := context.Background()
	f := newAccessFixture(t, accessRules())
	rep, perf, outsider := uuid.New(), uuid.New(), uuid.New()
	f.members[[2]uuid.UUID{rep, f.part}] = []string{"representative"}
	f.members[[2]uuid.UUID{perf, f.part}] = []string{"performer"}

	check := func(name string, v Viewer, wantRead, wantEdit bool) {
		t.Helper()
		r, e, err := f.svc.Access(ctx, v, f.sub)
		if err != nil || r != wantRead || e != wantEdit {
			t.Errorf("%s: read=%v edit=%v err=%v（want %v %v）", name, r, e, err, wantRead, wantEdit)
		}
	}
	check("管理者", Viewer{PersonID: uuid.New(), IsAdmin: true}, true, true)
	check("提出できる役割", Viewer{PersonID: rep}, true, true)
	check("読むだけの構成員", Viewer{PersonID: perf}, true, false)
	check("所属でない人", Viewer{PersonID: outsider}, false, false)
}

// 回答者ごとのアンケートは回答者本人が書け、ほかの構成員は読めない（11-FR-72）。
func TestAccessRespondentScoped(t *testing.T) {
	ctx := context.Background()
	f := newAccessFixture(t, accessRules())
	respondent, other := uuid.New(), uuid.New()
	f.members[[2]uuid.UUID{respondent, f.part}] = []string{"performer"}
	f.members[[2]uuid.UUID{other, f.part}] = []string{"representative"}
	f.sub.RespondentID = &respondent
	f.store.subs[f.sub.ID] = f.sub

	r, e, err := f.svc.Access(ctx, Viewer{PersonID: respondent}, f.sub)
	if err != nil || !r || !e {
		t.Errorf("回答者本人: read=%v edit=%v err=%v", r, e, err)
	}
	r, e, err = f.svc.Access(ctx, Viewer{PersonID: other}, f.sub)
	if err != nil || r || e {
		t.Errorf("同じ参加のほかの人: read=%v edit=%v err=%v", r, e, err)
	}
	// 段のあるアンケートは、段の担当が読める
	reviewer := uuid.New()
	f.store.stages = []Stage{{Position: 1, Role: "section"}}
	f.svc.Reviewers = fakeReviewers{assignees: map[string][]uuid.UUID{"section": {reviewer}}}
	r, e, err = f.svc.Access(ctx, Viewer{PersonID: reviewer}, f.sub)
	if err != nil || !r || e {
		t.Errorf("段の担当: read=%v edit=%v err=%v", r, e, err)
	}
}

// 要件の段の担当は読むだけ（審査）。担当でない人は見えない。
func TestAccessReviewerReadOnly(t *testing.T) {
	ctx := context.Background()
	f := newAccessFixture(t, accessRules())
	reviewer, notAssigned := uuid.New(), uuid.New()
	f.store.stages = []Stage{{Position: 1, Role: "section"}}
	f.svc.Reviewers = fakeReviewers{assignees: map[string][]uuid.UUID{"section": {reviewer}}}

	r, e, err := f.svc.Access(ctx, Viewer{PersonID: reviewer}, f.sub)
	if err != nil || !r || e {
		t.Errorf("担当: read=%v edit=%v err=%v", r, e, err)
	}
	r, e, err = f.svc.Access(ctx, Viewer{PersonID: notAssigned}, f.sub)
	if err != nil || r || e {
		t.Errorf("担当でない人: read=%v edit=%v err=%v", r, e, err)
	}
}

// 所属の確かめる先がなければ、管理者以外は読めない（閉じた側に倒す）。
func TestAccessNilMembersFailsClosed(t *testing.T) {
	ctx := context.Background()
	f := newAccessFixture(t, accessRules())
	f.svc.Members = nil
	person := uuid.New()
	f.members[[2]uuid.UUID{person, f.part}] = []string{"representative"}
	r, e, err := f.svc.Access(ctx, Viewer{PersonID: person}, f.sub)
	if err != nil || r || e {
		t.Errorf("Members なし: read=%v edit=%v err=%v", r, e, err)
	}
	r, e, err = f.svc.Access(ctx, Viewer{PersonID: uuid.New(), IsAdmin: true}, f.sub)
	if err != nil || !r || !e {
		t.Errorf("管理者は Members なしでも: read=%v edit=%v err=%v", r, e, err)
	}
}

// 読めない提出は存在を隠し、読めるだけなら書く操作を拒む。
func TestReadableAndEditableSubmission(t *testing.T) {
	ctx := context.Background()
	f := newAccessFixture(t, accessRules())
	perf, outsider := uuid.New(), uuid.New()
	f.members[[2]uuid.UUID{perf, f.part}] = []string{"performer"}

	if _, err := f.svc.ReadableSubmission(ctx, Viewer{PersonID: outsider}, f.sub.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("所属でない人の読み: %v", err)
	}
	if _, err := f.svc.ReadableSubmission(ctx, Viewer{PersonID: perf}, f.sub.ID); err != nil {
		t.Errorf("構成員の読み: %v", err)
	}
	if _, err := f.svc.EditableSubmission(ctx, Viewer{PersonID: perf}, f.sub.ID); !errors.Is(err, ErrSubmitNotAllowed) {
		t.Errorf("読むだけの構成員の書き: %v", err)
	}
	if _, err := f.svc.EditableSubmission(ctx, Viewer{PersonID: outsider}, f.sub.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("所属でない人の書き: %v", err)
	}
}

// 参加の提出の一覧: 管理者は全部、構成員は回答者ごとのものを除く、所属でない人は見えない。
func TestParticipationSubmissions(t *testing.T) {
	ctx := context.Background()
	f := newAccessFixture(t, accessRules())
	member, outsider, respondent := uuid.New(), uuid.New(), uuid.New()
	f.members[[2]uuid.UUID{member, f.part}] = []string{"representative"}
	scoped := Submission{ID: uuid.New(), ParticipationID: f.part, RequirementID: uuid.New(), RespondentID: &respondent}
	f.store.subs[scoped.ID] = scoped

	all, err := f.svc.ParticipationSubmissions(ctx, Viewer{PersonID: uuid.New(), IsAdmin: true}, f.part)
	if err != nil || len(all) != 2 {
		t.Fatalf("管理者: %d件 %v", len(all), err)
	}
	mine, err := f.svc.ParticipationSubmissions(ctx, Viewer{PersonID: member}, f.part)
	if err != nil || len(mine) != 1 || mine[0].ID != f.sub.ID {
		t.Fatalf("構成員: %+v %v", mine, err)
	}
	if _, err := f.svc.ParticipationSubmissions(ctx, Viewer{PersonID: outsider}, f.part); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("所属でない人: %v", err)
	}
}

// 添付先の閲覧: ファイルを添付している提出を読める人だけ、そのファイルを読める（11-FR-53）。
func TestReadableAttachment(t *testing.T) {
	ctx := context.Background()
	f := newAccessFixture(t, accessRules())
	rep, outsider := uuid.New(), uuid.New()
	f.members[[2]uuid.UUID{rep, f.part}] = []string{"representative"}
	draftFile, revFile, other := uuid.New(), uuid.New(), uuid.New()
	f.sub.DraftFileIDs = []uuid.UUID{draftFile}
	f.store.subs[f.sub.ID] = f.sub
	f.store.revs[f.sub.ID] = []Revision{{ID: uuid.New(), SubmissionID: f.sub.ID, Number: 1, FileIDs: []uuid.UUID{revFile}}}

	check := func(name string, v Viewer, file uuid.UUID, want bool) {
		t.Helper()
		got, err := f.svc.ReadableAttachment(ctx, v, file)
		if err != nil || got != want {
			t.Fatalf("%s: got %v %v, want %v", name, got, err, want)
		}
	}
	check("参加の構成員は下書きの添付を読める", Viewer{PersonID: rep}, draftFile, true)
	check("参加の構成員は改訂の添付を読める", Viewer{PersonID: rep}, revFile, true)
	check("所属でない人は読めない", Viewer{PersonID: outsider}, draftFile, false)
	check("添付のないファイルは読めない", Viewer{PersonID: rep}, other, false)
	check("管理者は読める", Viewer{PersonID: outsider, IsAdmin: true}, revFile, true)
}
