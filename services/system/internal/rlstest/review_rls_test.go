package rlstest_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/tx"
	pg "github.com/fumikun/hr/services/system/internal/documents/submission/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/documents/submission/app"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// 審査（11-FR-30・33）が、本番の制限つきの役割（hr_app・RLS が効く）でも担当教員について通ることを確かめる。
// 担当教員は職員（staff）ではない。参加の担当（participation_advisor）として、その参加の提出だけ審査できる。

// reviewService は hr_app の接続で動く審査の口。
func reviewService(f *fixture) *app.Service {
	r := tx.NewRunner(f.app)
	st := pg.NewStore(r)
	return &app.Service{
		Store:          st,
		Comments:       st,
		ReviewDrafts:   st,
		RoleStore:      st,
		Reviewers:      pg.NewReviewers(r),
		Participations: pg.NewReviewers(r),
		Members:        pg.NewReviewers(r),
		Events:         nopEvents{},
		Due:            fixedDue{},
		Now:            func() time.Time { return f.now },
	}
}

// fixedDue は段の期限を、開始から営業日の数だけ 24 時間ずつ後にする（テストの暦）。
type fixedDue struct{}

func (fixedDue) StageDue(_ context.Context, started time.Time, days int) (time.Time, error) {
	return started.Add(time.Duration(days) * 24 * time.Hour), nil
}

// recordingInbox は作られた「やること」を記録し、受信箱の項目の行も入れる（対応表の外部キーのため）。
type recordingInbox struct {
	owner *pgxpool.Pool
	items []app.TodoItem
}

func (r *recordingInbox) AddTodo(ctx context.Context, it app.TodoItem) error {
	if _, err := r.owner.Exec(ctx, `INSERT INTO inbox_item (id, person_id, kind, title, body, link, source, created_at)
VALUES ($1, $2, 'todo', $3, $4, $5, $6, now())`, it.ID, it.PersonID, it.Title, it.Body, it.Link, it.Source); err != nil {
		return err
	}
	r.items = append(r.items, it)
	return nil
}
func (r *recordingInbox) CompleteTodo(context.Context, uuid.UUID) error { return nil }

// submittedAt は fixture の提出に提出の時刻を入れる（審査待ちは提出の時刻が要る）。
func submittedAt(t *testing.T, f *fixture, id uuid.UUID) {
	t.Helper()
	mustExec(t, f.owner, `UPDATE submission SET submitted_at = $2 WHERE id = $1`, id, f.now)
}

// (c2) 担当教員の審査待ちは、RLS の下で自分の参加の提出だけ出る。
func TestAdvisorQueueUnderRLS(t *testing.T) {
	f := setup(t)
	addTeacherStage(t, f)
	submittedAt(t, f, f.subA)
	submittedAt(t, f, f.subB)
	svc := reviewService(f)
	var fy uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT fiscal_year_id FROM requirement WHERE id = $1`, f.reqID).Scan(&fy); err != nil {
		t.Fatal(err)
	}
	items, err := svc.ReviewQueue(as(f.advisor, false, false), f.advisor, fy)
	if err != nil {
		t.Fatalf("担当教員の審査待ち（RLS の下）: %v", err)
	}
	if len(items) != 1 || items[0].SubmissionID != f.subA {
		t.Fatalf("担当教員の審査待ち: 想定は参加 A の提出 1 件、実際 %+v", items)
	}
	if items[0].StageDueAt == nil {
		t.Fatal("段の期限が付いていない")
	}
}

// (c3) 担当教員は、RLS の下で審査の画面の材料を読め、審査できると分かる。
func TestAdvisorReviewContextUnderRLS(t *testing.T) {
	f := setup(t)
	addTeacherStage(t, f)
	submittedAt(t, f, f.subA)
	svc := reviewService(f)
	rc, err := svc.ReviewContextOf(as(f.advisor, false, false), app.Viewer{PersonID: f.advisor}, f.subA)
	if err != nil {
		t.Fatalf("担当教員の審査の材料（RLS の下）: %v", err)
	}
	if !rc.CanReview || rc.Participation.Name != "店A" || rc.Participation.OrganizationName != "団体A" {
		t.Fatalf("審査の材料: %+v", rc)
	}
	// 担当でない参加の提出は、材料を見られない（存在を隠す）
	if _, err := svc.ReviewContextOf(as(f.advisor, false, false), app.Viewer{PersonID: f.advisor}, f.subB); err == nil {
		t.Fatal("担当でない参加の審査の材料が見えた")
	}
}

// (c4) 団体の人が書いたコメントは submitter、担当教員のコメントは reviewer。団体の人には、自分の側の名前だけ見える。
func TestCommentSidesUnderRLS(t *testing.T) {
	f := setup(t)
	addTeacherStage(t, f)
	mustExec(t, f.owner, `INSERT INTO comment (id, revision_id, pointer, author_id, body, created_at) VALUES
	  ($1, $2, NULL, $3, '団体の確認', $5),
	  ($4, $2, NULL, $6, '教員の確認', $5)`, uuid.New(), f.revA, f.colleague, uuid.New(), f.now, f.advisor)
	svc := reviewService(f)
	sub, err := svc.Get(as(f.member, false, false), f.subA)
	if err != nil {
		t.Fatal(err)
	}
	// 団体の人（member）から見る
	views, err := svc.CommentViewsOf(as(f.member, false, false), app.Viewer{PersonID: f.member}, sub)
	if err != nil {
		t.Fatalf("団体の人のコメントの一覧（RLS の下）: %v", err)
	}
	if len(views) != 2 {
		t.Fatalf("コメント: %d 件", len(views))
	}
	for _, v := range views {
		switch v.AuthorID {
		case f.colleague:
			if v.AuthorSide != app.SideSubmitter || v.AuthorName != "人" {
				t.Fatalf("団体の人の側が正しくない（同じ団体の名前は見える）: %+v", v)
			}
		case f.advisor:
			if v.AuthorSide != app.SideReviewer || v.AuthorName != "" {
				t.Fatalf("教員の側・名前が団体の人に漏れている: %+v", v)
			}
		}
	}
}

// (d) 購読者（人のいない文脈）の段の始まりは、RLS の下でも「やること」を作る。古いイベントは作らない。
func TestStageStartedSubscriberUnderRLS(t *testing.T) {
	f := setup(t)
	addTeacherStage(t, f)
	submittedAt(t, f, f.subA)
	r := tx.NewRunner(f.app)
	inbox := &recordingInbox{owner: f.owner}
	tasks := &app.ReviewTasks{Store: pg.NewStore(r), Reviewers: pg.NewReviewers(r), Inbox: inbox, Due: fixedDue{}}
	ev := app.StageStarted{SubmissionID: f.subA, RevisionID: f.revA, ParticipationID: f.partA,
		RequirementName: "販売届", OrganizationName: "団体A", ParticipationName: "店A",
		Position: 1, Role: "supervising_teacher", StartedAt: f.now, DeadlineDays: 3}
	if err := tasks.StageStarted(context.Background(), ev); err != nil {
		t.Fatalf("段の始まり（人のいない文脈・RLS の下）: %v", err)
	}
	if len(inbox.items) != 1 || inbox.items[0].PersonID != f.advisor || inbox.items[0].DueAt == nil {
		t.Fatalf("やること: %+v", inbox.items)
	}
	// 同じイベントが再送されても、二件目は作らない
	if err := tasks.StageStarted(context.Background(), ev); err != nil {
		t.Fatal(err)
	}
	if len(inbox.items) != 1 {
		t.Fatalf("再送で重複した: %d 件", len(inbox.items))
	}
	// 届いたときに提出が別の改訂になっていれば、作らない（古いイベント）
	stale := ev
	stale.RevisionID = uuid.New()
	stale.Position = 1
	inbox2 := &recordingInbox{owner: f.owner}
	tasks.Inbox = inbox2
	if err := tasks.StageStarted(context.Background(), stale); err != nil {
		t.Fatal(err)
	}
	if len(inbox2.items) != 0 {
		t.Fatalf("古い改訂のイベントで「やること」が作られた: %+v", inbox2.items)
	}
}

// 担当教員の段（1段）を要件に足す。
func addTeacherStage(t *testing.T, f *fixture) {
	t.Helper()
	mustExec(t, f.owner, `INSERT INTO review_stage (requirement_id, position, role, pass_rule, deadline_business_days) VALUES ($1, 1, 'supervising_teacher', 'one', 3)`, f.reqID)
}

// (c) 担当教員は、自分の参加の提出を RLS の下で開き、判断し、承認できる。
func TestAdvisorCanReviewUnderRLS(t *testing.T) {
	f := setup(t)
	addTeacherStage(t, f)
	svc := reviewService(f)
	ctx := as(f.advisor, false, false)

	started, err := svc.StartReview(ctx, f.advisor, f.subA, versionOf(t, f, f.subA))
	if err != nil || started.Status != domain.StatusReviewing {
		t.Fatalf("担当教員が審査を開けない（RLS の下）: %+v %v", started, err)
	}
	saved, err := svc.SaveReviewerData(ctx, f.advisor, f.subA, started.Version, json.RawMessage(`{"note":"確認した"}`))
	if err != nil {
		t.Fatalf("審査者の項目を保存できない（RLS の下）: %v", err)
	}
	done, err := svc.Decide(ctx, f.advisor, f.subA, saved.Version, domain.DecisionApprove, "")
	if err != nil || done.Status != domain.StatusApproved {
		t.Fatalf("担当教員が承認できない（RLS の下）: %+v %v", done, err)
	}
	// 判断は残る（改訂に記録）
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM review r JOIN revision v ON v.id = r.revision_id WHERE v.submission_id = $1 AND r.reviewer_id = $2`, f.subA, f.advisor).Scan(&n); err != nil || n != 1 {
		t.Fatalf("判断の記録: %d 件 %v", n, err)
	}
}

// 担当教員でも、別の参加の提出は RLS の下で審査できない（見えないので、開けない・判断できない）。
func TestAdvisorCannotReviewOtherParticipationUnderRLS(t *testing.T) {
	f := setup(t)
	addTeacherStage(t, f)
	svc := reviewService(f)
	ctx := as(f.advisor, false, false)

	if _, err := svc.StartReview(ctx, f.advisor, f.subB, versionOf(t, f, f.subB)); err == nil {
		t.Fatal("担当でない参加の提出を審査の画面で開けた")
	}
}

// (d) 担当教員は、自分の参加の審査の下書きを書ける（RLS の下）。構成員の接続からは、下書きが一行も見えない。
func TestReviewDraftsUnderRLS(t *testing.T) {
	f := setup(t)
	addTeacherStage(t, f)
	svc := reviewService(f)
	ctx := as(f.advisor, false, false)

	if _, err := svc.StartReview(ctx, f.advisor, f.subA, versionOf(t, f, f.subA)); err != nil {
		t.Fatalf("担当教員が審査を開けない（RLS の下）: %v", err)
	}
	if _, err := svc.CreateReviewDraft(ctx, f.advisor, f.subA, app.ReviewDraftInput{Kind: app.DraftComment, Body: "金額を確認してください"}); err != nil {
		t.Fatalf("担当教員が下書きを書けない（RLS の下）: %v", err)
	}
	// 所有者の接続で、下書きが一行あることを確かめる
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM review_draft WHERE submission_id = $1`, f.subA).Scan(&n); err != nil || n != 1 {
		t.Fatalf("下書きの行: %d 件 %v", n, err)
	}
	// 構成員の接続（hr_app・RLS）からは、審査の下書きは見えない
	r := tx.NewRunner(f.app)
	if err := r.Run(as(f.member, false, false), func(ctx context.Context) error {
		return r.Querier(ctx).QueryRow(ctx, `SELECT count(*) FROM review_draft`).Scan(&n)
	}); err != nil || n != 0 {
		t.Fatalf("構成員に下書きが %d 行見えた: %v", n, err)
	}
}
