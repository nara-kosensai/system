package app

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// 提出前の確認（11-FR-81）の試験。担当の代表者（f.actor）と調理従事者が確認する。
// personMembers は人ごとの役割（参加は問わない）。書ける代表者を作るための試験用の所属の確かめ。
type personMembers map[uuid.UUID][]string

func (m personMembers) MemberRoles(_ context.Context, person, _ uuid.UUID) ([]string, error) {
	return m[person], nil
}

func confirmFixture(t *testing.T) (*fixture, uuid.UUID, uuid.UUID) {
	t.Helper()
	rules := baseRules()
	rules.ConfirmRoles = []string{"representative", "cook"}
	rules.SubmitterRoles = []string{"representative"}
	f := setup(t, rules)
	cook := uuid.New()
	f.svc.Members = personMembers{f.actor: {"representative"}}
	f.store.holders = map[string][]uuid.UUID{"representative": {f.actor}, "cook": {cook}}
	if _, err := f.svc.SaveDraft(context.Background(), f.actor, f.sub, 1, json.RawMessage(`{"name":"模擬店"}`), nil); err != nil {
		t.Fatal(err)
	}
	return f, cook, uuid.New() // 三人目は対象者でない
}

func TestConfirmationFlowBlocksSubmitUntilEveryoneConfirms(t *testing.T) {
	ctx := context.Background()
	f, cook, stranger := confirmFixture(t)
	me := Viewer{PersonID: f.actor}

	started, err := f.svc.StartConfirmation(ctx, me, f.sub, 2)
	if err != nil || started.ConfirmStartedAt == nil || started.Version != 3 || started.Status != domain.StatusDraft {
		t.Fatalf("開始: %+v %v", started, err)
	}
	if _, err := f.svc.SaveDraft(ctx, f.actor, f.sub, 3, json.RawMessage(`{"name":"別"}`), nil); !errors.Is(err, domain.ErrConfirming) {
		t.Fatalf("確認中に下書きを書けた: %v", err)
	}
	if _, err := f.svc.Submit(ctx, f.actor, f.sub, 3); !errors.Is(err, domain.ErrConfirmationRequired) {
		t.Fatalf("全員の確認の前に提出できた: %v", err)
	}
	if _, err := f.svc.Confirm(ctx, Viewer{PersonID: stranger}, f.sub, 3, nil); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("読めない人に提出が見えた: %v", err)
	}
	if _, err := f.svc.Confirm(ctx, Viewer{PersonID: cook}, f.sub, 2, nil); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("古い版で確認できた: %v", err)
	}
	if _, err := f.svc.Confirm(ctx, Viewer{PersonID: cook}, f.sub, 3, nil); err != nil {
		t.Fatalf("調理従事者の確認: %v", err)
	}
	if _, err := f.svc.Confirm(ctx, Viewer{PersonID: cook}, f.sub, 3, nil); err != nil {
		t.Fatalf("二度目の確認は成功扱いのはず: %v", err)
	}
	if cur, _ := f.svc.Get(ctx, f.sub); cur.Version != 3 {
		t.Fatalf("確認で版が変わった: %d", cur.Version)
	}
	if _, err := f.svc.Submit(ctx, f.actor, f.sub, 3); !errors.Is(err, domain.ErrConfirmationRequired) {
		t.Fatalf("代表者が未確認なのに提出できた: %v", err)
	}
	if _, err := f.svc.Confirm(ctx, me, f.sub, 3, nil); err != nil {
		t.Fatalf("代表者の確認: %v", err)
	}
	done, err := f.svc.Submit(ctx, f.actor, f.sub, 3)
	if err != nil {
		t.Fatalf("全員が確認したあとの提出: %v", err)
	}
	if done.ConfirmStartedAt != nil || len(f.store.confirms[f.sub]) != 0 {
		t.Fatalf("提出で確認が終わっていない: %+v confirms=%v", done, f.store.confirms[f.sub])
	}
}

func TestConfirmationCancelResetsRecords(t *testing.T) {
	ctx := context.Background()
	f, cook, _ := confirmFixture(t)
	if _, err := f.svc.StartConfirmation(ctx, Viewer{PersonID: f.actor}, f.sub, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Confirm(ctx, Viewer{PersonID: cook}, f.sub, 3, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CancelConfirmation(ctx, Viewer{PersonID: f.actor}, f.sub, 2); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("古い版で中止できた: %v", err)
	}
	cancelled, err := f.svc.CancelConfirmation(ctx, Viewer{PersonID: f.actor}, f.sub, 3)
	if err != nil || cancelled.ConfirmStartedAt != nil || cancelled.Version != 4 {
		t.Fatalf("中止: %+v %v", cancelled, err)
	}
	if len(f.store.confirms[f.sub]) != 0 {
		t.Fatal("中止で確認の記録が残った")
	}
	if _, err := f.svc.SaveDraft(ctx, f.actor, f.sub, 4, json.RawMessage(`{"name":"再開"}`), nil); err != nil {
		t.Fatalf("中止のあとは下書きを書ける: %v", err)
	}
	if _, err := f.svc.CancelConfirmation(ctx, Viewer{PersonID: f.actor}, f.sub, 5); !errors.Is(err, domain.ErrNotConfirming) {
		t.Fatalf("確認中でないのに中止できた: %v", err)
	}
}

func TestStartConfirmationNeedsEveryRoleFilled(t *testing.T) {
	ctx := context.Background()
	f, _, _ := confirmFixture(t)
	f.store.holders["cook"] = nil
	if _, err := f.svc.StartConfirmation(ctx, Viewer{PersonID: f.actor}, f.sub, 2); !errors.Is(err, domain.ErrConfirmerMissing) {
		t.Fatalf("人のいない役割で開始できた: %v", err)
	}
	if cur, _ := f.svc.Get(ctx, f.sub); cur.Version != 2 || cur.ConfirmStartedAt != nil {
		t.Fatalf("失敗した開始で版や確認中が変わった: %+v", cur)
	}
}

func TestStartConfirmationRunsSubmitChecks(t *testing.T) {
	ctx := context.Background()
	f, _, _ := confirmFixture(t)
	f.store.rules.Published = false
	if _, err := f.svc.StartConfirmation(ctx, Viewer{PersonID: f.actor}, f.sub, 2); !errors.Is(err, domain.ErrNotSubmittable) {
		t.Fatalf("公開していない要件で開始できた: %v", err)
	}
	f.store.rules.Published = true
	f.store.rules.ConfirmRoles = nil
	if _, err := f.svc.StartConfirmation(ctx, Viewer{PersonID: f.actor}, f.sub, 2); !errors.Is(err, domain.ErrNoConfirmation) {
		t.Fatalf("確認のない様式で開始できた: %v", err)
	}
}

func TestTeacherReadsButCannotEdit(t *testing.T) {
	ctx := context.Background()
	f, _, _ := confirmFixture(t)
	teacher := uuid.New()
	f.store.rules.ConfirmRoles = []string{"representative", "supervising_teacher"}
	f.store.holders["supervising_teacher"] = []uuid.UUID{teacher}
	v := Viewer{PersonID: teacher}
	canRead, canEdit, err := f.svc.Access(ctx, v, mustGet(t, f))
	if err != nil || !canRead || canEdit {
		t.Fatalf("担当教員: read=%v edit=%v err=%v", canRead, canEdit, err)
	}
	if _, err := f.svc.EditableSubmission(ctx, v, f.sub); !errors.Is(err, ErrSubmitNotAllowed) {
		t.Fatalf("担当教員が書けた: %v", err)
	}
	view, err := f.svc.ConfirmationOf(ctx, v, f.sub)
	if err != nil || view.Confirming || len(view.Confirmers) != 2 {
		t.Fatalf("確認の状態: %+v %v", view, err)
	}
}

func mustGet(t *testing.T, f *fixture) Submission {
	t.Helper()
	s, err := f.svc.Get(context.Background(), f.sub)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// inboxFake は受信箱の記録（確認の「やること」の試験用）。
type inboxFake struct {
	todos     []TodoItem
	completed []uuid.UUID
}

func (i *inboxFake) AddTodo(_ context.Context, it TodoItem) error {
	i.todos = append(i.todos, it)
	return nil
}

func (i *inboxFake) CompleteTodo(_ context.Context, id uuid.UUID) error {
	i.completed = append(i.completed, id)
	return nil
}

func TestConfirmTasksAreIdempotentAndIgnoreStaleVersions(t *testing.T) {
	ctx := context.Background()
	f, cook, _ := confirmFixture(t)
	inbox := &inboxFake{}
	tasks := &ConfirmTasks{Store: f.store, Inbox: inbox}
	if _, err := f.svc.StartConfirmation(ctx, Viewer{PersonID: f.actor}, f.sub, 2); err != nil {
		t.Fatal(err)
	}
	ev := ConfirmStarted{SubmissionID: f.sub, Version: 3, RequirementName: "誓約書", OrganizationName: "団体", ParticipationName: "企画"}
	if err := tasks.Started(ctx, ev); err != nil {
		t.Fatal(err)
	}
	if err := tasks.Started(ctx, ev); err != nil { // 再送
		t.Fatal(err)
	}
	if len(inbox.todos) != 2 {
		t.Fatalf("todo = %d, want 2（代表者と調理従事者）", len(inbox.todos))
	}
	stale := ev
	stale.Version = 2
	if err := tasks.Started(ctx, stale); err != nil || len(inbox.todos) != 2 {
		t.Fatalf("古い版のイベントで todo が増えた: %d %v", len(inbox.todos), err)
	}
	if _, err := f.svc.Confirm(ctx, Viewer{PersonID: cook}, f.sub, 3, nil); err != nil {
		t.Fatal(err)
	}
	// 確認済みの人には、あとから todo を作らない
	if err := tasks.Started(ctx, ev); err != nil || len(inbox.todos) != 2 {
		t.Fatalf("確認済みの人に todo: %d %v", len(inbox.todos), err)
	}
}
