package rlstest_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/tx"
	dirpg "github.com/fumikun/hr/services/system/internal/directory/adapter/out/pg"
	dirapp "github.com/fumikun/hr/services/system/internal/directory/app"
	dirdomain "github.com/fumikun/hr/services/system/internal/directory/domain"
	subpg "github.com/fumikun/hr/services/system/internal/documents/submission/adapter/out/pg"
	subapp "github.com/fumikun/hr/services/system/internal/documents/submission/app"
	subdomain "github.com/fumikun/hr/services/system/internal/documents/submission/domain"
	filespg "github.com/fumikun/hr/services/system/internal/files/adapter/out/pg"
	privacypg "github.com/fumikun/hr/services/system/internal/privacy/adapter/out/pg"
)

// このファイルは、業務の流れ（認可は済んだ後の内部の確かめ）が、hr_app の接続（RLS が効く）でも通ることを確かめる。
// 認可は呼ぶ側で決まっていて、RLS の迂回は内部の読みだけ（tx.Bypass）にある。

// mustExec は所有者の接続で SQL を実行する（フィクスチャの追加）。
func mustExec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("fixture: %v\n%s", err, sql)
	}
}

// ledgerIDs は参加A の団体と年度を、所有者の接続で返す。
func ledgerIDs(t *testing.T, f *fixture) (org, fy uuid.UUID) {
	t.Helper()
	if err := f.owner.QueryRow(context.Background(), `SELECT organization_id, fiscal_year_id FROM participation WHERE id = $1`, f.partA).Scan(&org, &fy); err != nil {
		t.Fatal(err)
	}
	return org, fy
}

// versionOf は提出の今の版を、所有者の接続で返す。
func versionOf(t *testing.T, f *fixture, id uuid.UUID) int {
	t.Helper()
	var v int
	if err := f.owner.QueryRow(context.Background(), `SELECT version FROM submission WHERE id = $1`, id).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func dirService(f *fixture) *dirapp.Service {
	return &dirapp.Service{Store: dirpg.NewStore(tx.NewRunner(f.app)), Now: func() time.Time { return f.now }}
}

// fileStatuses は提出の Files の口を、files の店で作る（本番の配線と同じ読み方）。
type fileStatuses struct{ st *filespg.Store }

func (a fileStatuses) FileStatus(ctx context.Context, id uuid.UUID) (uuid.UUID, string, error) {
	fl, err := a.st.FileByID(ctx, id)
	return fl.OwnerID, fl.Status, err
}

func subService(f *fixture) *subapp.Service {
	r := tx.NewRunner(f.app)
	return &subapp.Service{
		Store:     subpg.NewStore(r),
		Reviewers: subpg.NewReviewers(r),
		Files:     fileStatuses{st: filespg.NewStore(r)},
		Events:    nopEvents{},
		Now:       func() time.Time { return f.now },
	}
}

// (a) 代表者が、同じ種類の別の団体の参加に入っている人を登録しようとすると、10-FR-40 で拒まれる。
// 代表者は参加A の所属だけ見えるので、別の団体の参加C の所属を、RLS の下で読めていなければ見落とす。
func TestRepresentativeRegistrationSeesOtherOrganizationsSameKind(t *testing.T) {
	f := setup(t)
	_, fy := ledgerIDs(t, f)
	// 団体C の shop の参加に newbie が入っている（参加A と同じ種類 shop）
	org3, partC := uuid.New(), uuid.New()
	mustExec(t, f.owner, `INSERT INTO organization (id, name, kind) VALUES ($1, '団体C', 'club')`, org3)
	mustExec(t, f.owner, `INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', '店C')`, partC, org3, fy)
	mustExec(t, f.owner, `INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'member')`, uuid.New(), partC, f.newbie)

	svc := dirService(f)
	rep := as(f.member, false, false)
	_, err := svc.RegisterMembership(rep, f.partA, f.newbie, dirdomain.Role("member"))
	rv, ok := dirapp.RuleViolationOf(err)
	if !ok || rv.Rule != "one-organization-per-kind" {
		t.Fatalf("同じ種類の別の団体の所属を見落とした: %v", err)
	}

	// 別の団体の所属がない人は、代表者が登録できる（ルールで止まりすぎないこと）
	id, err := svc.RegisterMembership(rep, f.partA, f.staffer, dirdomain.Role("member"))
	if err != nil {
		t.Fatalf("ルールに合う人の登録: %v", err)
	}
	wantIDs(t, "代表者から見た参加A の所属", idsOf(t, f.app, rep, qMem), f.memA, f.memColleague, id)
}

// (b) 担当教員（参加B の担当。所属ではない）は、参加B の提出を審査できる（RLS の下でも）。
// 担当でない教員には、参加B の提出は見えない。
func TestSupervisingTeacherReviewsOwnParticipation(t *testing.T) {
	f := setup(t)
	_, fy := ledgerIDs(t, f)
	teacher := uuid.New()
	mustExec(t, f.owner, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, $2, '教員', 'teacher')`, teacher, "t-"+teacher.String()+"@example.invalid")
	mustExec(t, f.owner, `INSERT INTO participation_advisor (participation_id, person_id, fiscal_year_id) VALUES ($1, $2, $3)`, f.partB, teacher, fy)
	mustExec(t, f.owner, `INSERT INTO review_stage (requirement_id, position, role, pass_rule, deadline_business_days) VALUES ($1, 1, 'supervising_teacher', 'one', 5)`, f.reqID)

	svc := subService(f)
	v := versionOf(t, f, f.subB)

	// 担当でない教員（参加A だけの担当）には、参加B の提出は見えない
	if _, err := svc.StartReview(as(f.advisor, false, false), f.advisor, f.subB, v); !errors.Is(err, subdomain.ErrNotFound) {
		t.Fatalf("担当でない教員が参加B の提出を見られた: %v", err)
	}
	// 担当の教員は、審査を始めて承認できる
	started, err := svc.StartReview(as(teacher, false, false), teacher, f.subB, v)
	if err != nil || started.Status != subdomain.StatusReviewing {
		t.Fatalf("担当教員の審査の開始: %+v %v", started, err)
	}
	decided, err := svc.Decide(as(teacher, false, false), teacher, f.subB, started.Version, subdomain.DecisionApprove, "")
	if err != nil || decided.Status != subdomain.StatusApproved {
		t.Fatalf("担当教員の承認: %+v %v", decided, err)
	}
}

// (c) 同じ参加のほかの構成員が上げた検査済みの添付を下書きに入れ、本人が提出できる。
func TestSubmitWithAttachmentFromAnotherMember(t *testing.T) {
	f := setup(t)
	colleagueFile := uuid.New()
	mustExec(t, f.owner, `INSERT INTO file_object (id, owner_id, name, kind, size, sha256, status, created_at, updated_at)
		VALUES ($1, $2, 'b.pdf', 'pdf', 3, 'y', 'clean', $3, $3)`, colleagueFile, f.colleague, f.now)
	mustExec(t, f.owner, `INSERT INTO file_blob (file_id, data) VALUES ($1, '\x010203')`, colleagueFile)

	svc := subService(f)
	// 同じ参加の別の構成員（colleague）が、添付つきで下書きを保存する
	draft, err := svc.SaveDraft(as(f.colleague, false, false), f.colleague, f.subDraft, 1,
		json.RawMessage(`{"name":"模擬店"}`), []uuid.UUID{colleagueFile})
	if err != nil {
		t.Fatalf("添付つきの下書き: %v", err)
	}
	// 本人（member）が提出する。添付は、本人の参加の下書きに入っているので見える
	sub, err := svc.Submit(as(f.member, false, false), f.member, f.subDraft, draft.Version)
	if err != nil || sub.Status != subdomain.StatusSubmitted {
		t.Fatalf("別の構成員の添付つきの提出: %+v %v", sub, err)
	}
}

// (d) 代表者の名簿には、団体のほかの参加の所属も入る（閲覧の認可は代表者）。
// 一般の構成員には名簿は出ない。
func TestRepresentativeRosterIncludesOrganizationOtherParticipations(t *testing.T) {
	f := setup(t)
	org, fy := ledgerIDs(t, f)
	// 団体A の展示の参加（参加A とは別の種類）に newbie が入っている
	partD := uuid.New()
	mustExec(t, f.owner, `INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'exhibit', '展示A')`, partD, org, fy)
	mustExec(t, f.owner, `INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'member')`, uuid.New(), partD, f.newbie)

	svc := dirService(f)
	rows, err := svc.RosterFor(as(f.member, false, false), f.member, false, org, fy)
	if err != nil {
		t.Fatalf("代表者の名簿: %v", err)
	}
	got := map[uuid.UUID]bool{}
	for _, r := range rows {
		got[r.PersonID] = true
	}
	for _, want := range []uuid.UUID{f.member, f.colleague, f.newbie} {
		if !got[want] {
			t.Fatalf("代表者の名簿に %s がない（同じ団体の別の参加の所属が落ちた）: %+v", want, rows)
		}
	}

	// 一般の構成員は名簿を見られない
	if _, err := svc.RosterFor(as(f.colleague, false, false), f.colleague, false, org, fy); !errors.Is(err, dirdomain.ErrForbidden) {
		t.Fatalf("一般の構成員が名簿を見られた: %v", err)
	}
}

// (e) 本人のデータの書き出しには、本人が所属を抜けた参加で出した改訂も入る（本人の行だけ）。
func TestPrivacyExportKeepsOwnRevisionAfterLeaving(t *testing.T) {
	f := setup(t)
	// outsider は参加B の所属を抜けた（参加B の提出と改訂は、もう RLS で見えない）
	mustExec(t, f.owner, `DELETE FROM membership WHERE id = $1`, f.memB)

	store := privacypg.NewStore(tx.NewRunner(f.app))
	out, err := store.Submissions(as(f.outsider, false, false), f.outsider.String())
	if err != nil {
		t.Fatalf("書き出し: %v", err)
	}
	// 本人が回答者の提出（subRespondent）と、本人が改訂を出した提出（subB）の二つ。subA（別の人の改訂）は入らない
	if len(out) != 2 {
		t.Fatalf("本人の提出が %d 件（想定は 2）: %+v", len(out), out)
	}
	revs := 0
	for _, s := range out {
		revs += len(s.Revisions)
	}
	if revs != 1 {
		t.Fatalf("本人の改訂が %d 件（想定は 1）", revs)
	}
}
