// Package rlstest は行レベルセキュリティ（SPEC-09 09-FR-20・21・23）を、hr_app の接続で確かめる。
// フィクスチャは所有者（superuser）の接続で入れ、見え方は hr_app の接続と ctx の主体で確かめる。
package rlstest_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/documents/submission/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/documents/submission/app"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// fixture は2つの参加（A・B）と、それぞれに関わる人・提出・改訂・所属・添付を持つ。
type fixture struct {
	owner *pgxpool.Pool // superuser（フィクスチャを入れる。RLS を迂回する）
	app   *pgxpool.Pool // hr_app（RLS が効く）
	now   time.Time

	member, colleague, advisor, staffer, outsider, newbie uuid.UUID
	partA, partB                                          uuid.UUID
	reqID                                                 uuid.UUID
	subA, subB, subRespondent, subDraft                   uuid.UUID
	revA, revB                                            uuid.UUID
	memA, memColleague, memB                              uuid.UUID
	fileMember, fileOutsider                              uuid.UUID
}

func setup(t *testing.T) *fixture {
	t.Helper()
	owner := testdb.New(t, true)
	f := &fixture{owner: owner, app: testdb.NewAppRole(t, owner), now: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)}
	ctx := context.Background()
	must := func(sql string, args ...any) {
		t.Helper()
		if _, err := owner.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("fixture: %v\n%s", err, sql)
		}
	}
	id := uuid.New
	f.member, f.colleague, f.advisor, f.staffer, f.outsider, f.newbie = id(), id(), id(), id(), id(), id()
	for i, p := range []uuid.UUID{f.member, f.colleague, f.advisor, f.staffer, f.outsider, f.newbie} {
		must(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, $2, '人', 'student')`, p, "rls-"+string(rune('a'+i))+"@example.invalid")
	}
	fy, org1, org2, dept, tpl, ver := id(), id(), id(), id(), id(), id()
	f.partA, f.partB, f.reqID = id(), id(), id()
	must(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 991, 'RLS テスト年度')`, fy)
	must(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体A', 'club'), ($2, '団体B', 'club')`, org1, org2)
	must(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $3, $4, 'shop', '店A'), ($2, $5, $4, 'exhibit', '展示B')`,
		f.partA, f.partB, org1, fy, org2)
	must(`INSERT INTO department (id, name) VALUES ($1, '所管')`, dept)
	must(`INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position) VALUES ($1, $2, $3, $4, 'member')`, id(), f.staffer, fy, dept)
	must(`INSERT INTO form_template (id, name, created_at) VALUES ($1, '販売届', $2)`, tpl, f.now)
	must(`INSERT INTO form_version (id, template_id, number, schema, published_at) VALUES ($1, $2, 1, '{"type":"object"}'::jsonb, $3)`, ver, tpl, f.now)
	// 提出は参加 × 要件ごとに1つ（11-FR-20）。下書きだけの提出は、別の要件に作る
	reqDraft := id()
	for _, r := range []uuid.UUID{f.reqID, reqDraft} {
		must(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, due_at, status, created_at)
		      VALUES ($1, $2, '販売届', $3, true, $4, 'published', $5)`, r, fy, ver, f.now.Add(48*time.Hour), f.now)
	}
	// 審査プロセスがないと提出で回答済みになる。段が構成員から見えることも、提出のテストで確かめる（11-FR-71）
	must(`INSERT INTO reviewer_role (key, name) VALUES ('department_staff', '所管部門のスタッフ') ON CONFLICT DO NOTHING`)
	must(`INSERT INTO review_stage (requirement_id, position, role, pass_rule, deadline_business_days) VALUES ($1, 1, 'department_staff', 'one', 3)`, reqDraft)

	// 所属と担当教員（参加A のメンバーは member と colleague。advisor は参加A の担当）
	f.memA, f.memColleague, f.memB = id(), id(), id()
	must(`INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'representative'), ($4, $2, $5, 'member'), ($6, $7, $8, 'member')`,
		f.memA, f.partA, f.member, f.memColleague, f.colleague, f.memB, f.partB, f.outsider)
	must(`INSERT INTO participation_advisor (participation_id, person_id, fiscal_year_id) VALUES ($1, $2, $3)`, f.partA, f.advisor, fy)

	// 提出。A は member の参加、B は別の参加。B には outsider 宛ての（本人だけの）提出もある
	f.subA, f.subB, f.subRespondent, f.subDraft = id(), id(), id(), id()
	f.revA, f.revB = id(), id()
	f.fileMember, f.fileOutsider = id(), id()
	must(`INSERT INTO submission (id, participation_id, requirement_id, status, updated_at, draft_file_ids) VALUES
	        ($1, $2, $3, 'submitted', $4, '[]'::jsonb),
	        ($5, $6, $3, 'submitted', $4, $7::jsonb)`,
		f.subA, f.partA, f.reqID, f.now, f.subB, f.partB, `["`+f.fileOutsider.String()+`"]`)
	must(`INSERT INTO submission (id, participation_id, requirement_id, respondent_person_id, status, updated_at)
	      VALUES ($1, $2, $3, $4, 'submitted', $5)`, f.subRespondent, f.partB, f.reqID, f.outsider, f.now)
	// 下書きだけの提出（SaveDraft・Submit の流れを試す）
	must(`INSERT INTO submission (id, participation_id, requirement_id, status, updated_at) VALUES ($1, $2, $3, 'not_started', $4)`,
		f.subDraft, f.partA, reqDraft, f.now)
	must(`INSERT INTO revision (id, submission_id, number, data, submitted_by, submitted_at) VALUES
	        ($1, $2, 1, '{"name":"A"}'::jsonb, $3, $4),
	        ($5, $6, 1, '{"name":"B"}'::jsonb, $7, $4)`,
		f.revA, f.subA, f.member, f.now, f.revB, f.subB, f.outsider)

	// 添付。member の添付と、B の提出から参照される outsider の添付
	for _, fo := range []struct {
		id, owner uuid.UUID
	}{{f.fileMember, f.member}, {f.fileOutsider, f.outsider}} {
		must(`INSERT INTO file_object (id, owner_id, name, kind, size, sha256, status, created_at, updated_at)
		      VALUES ($1, $2, 'a.pdf', 'pdf', 3, 'x', 'clean', $3, $3)`, fo.id, fo.owner, f.now)
		must(`INSERT INTO file_blob (file_id, data) VALUES ($1, '\x010203')`, fo.id)
	}
	return f
}

// as は主体付きの ctx。staff・admin は tx.Actor のフラグで決まる。
func as(pid uuid.UUID, staff, admin bool) context.Context {
	return tx.WithActor(context.Background(), tx.Actor{PersonID: pid, IsStaff: staff, IsAdmin: admin})
}

// idsOf は hr_app の接続で、ctx の主体として問い合わせた id の集合を返す。
func idsOf(t *testing.T, pool *pgxpool.Pool, ctx context.Context, q string) map[uuid.UUID]bool {
	t.Helper()
	rows, err := pool.Query(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[uuid.UUID]bool{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out[id] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func wantIDs(t *testing.T, what string, got map[uuid.UUID]bool, want ...uuid.UUID) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %d 件見えた。想定は %d 件: %v", what, len(got), len(want), got)
	}
	for _, w := range want {
		if !got[w] {
			t.Fatalf("%s: %s が見えない", what, w)
		}
	}
}

const (
	qSub  = `SELECT id FROM submission`
	qRev  = `SELECT id FROM revision`
	qMem  = `SELECT id FROM membership`
	qFile = `SELECT file_id FROM file_blob`
	qObj  = `SELECT id FROM file_object`
)

func TestAnonymousSeesNothing(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	for _, q := range []string{qSub, qRev, qMem, qFile, qObj} {
		if n := len(idsOf(t, f.app, ctx, q)); n != 0 {
			t.Fatalf("主体のない接続が %q を %d 件読めた", q, n)
		}
	}
}

func TestMemberSeesOwnParticipation(t *testing.T) {
	f := setup(t)
	m := as(f.member, false, false)
	wantIDs(t, "提出", idsOf(t, f.app, m, qSub), f.subA, f.subDraft)
	wantIDs(t, "改訂", idsOf(t, f.app, m, qRev), f.revA)
	wantIDs(t, "所属", idsOf(t, f.app, m, qMem), f.memA, f.memColleague)
	// 自分の添付だけ。B の提出から参照される添付は見えない
	wantIDs(t, "添付", idsOf(t, f.app, m, qObj), f.fileMember)
	wantIDs(t, "添付の中身", idsOf(t, f.app, m, qFile), f.fileMember)
}

func TestAdvisorSeesOwnParticipation(t *testing.T) {
	f := setup(t)
	a := as(f.advisor, false, false)
	wantIDs(t, "提出", idsOf(t, f.app, a, qSub), f.subA, f.subDraft)
	wantIDs(t, "改訂", idsOf(t, f.app, a, qRev), f.revA)
	wantIDs(t, "所属", idsOf(t, f.app, a, qMem), f.memA, f.memColleague)
}

func TestRespondentSeesOwnSurvey(t *testing.T) {
	f := setup(t)
	wantIDs(t, "アンケートの本人", idsOf(t, f.app, as(f.outsider, false, false), qSub), f.subRespondent, f.subB)
}

func TestStaffAndAdminSeeAll(t *testing.T) {
	f := setup(t)
	all := []uuid.UUID{f.subA, f.subB, f.subRespondent, f.subDraft}
	wantIDs(t, "スタッフの提出", idsOf(t, f.app, as(f.staffer, true, false), qSub), all...)
	wantIDs(t, "スタッフの改訂", idsOf(t, f.app, as(f.staffer, true, false), qRev), f.revA, f.revB)
	wantIDs(t, "管理者の提出", idsOf(t, f.app, as(f.newbie, false, true), qSub), all...)
	wantIDs(t, "管理者の所属", idsOf(t, f.app, as(f.newbie, false, true), qMem), f.memA, f.memColleague, f.memB)
}

func TestOutsiderSeesNothing(t *testing.T) {
	f := setup(t)
	o := as(f.newbie, false, false)
	for _, q := range []string{qSub, qRev, qMem, qObj} {
		if n := len(idsOf(t, f.app, o, q)); n != 0 {
			t.Fatalf("無関係の人が %q を %d 件読めた", q, n)
		}
	}
}

func TestSystemSeesAll(t *testing.T) {
	f := setup(t)
	s := tx.WithSystem(context.Background())
	wantIDs(t, "システムの提出", idsOf(t, f.app, s, qSub), f.subA, f.subB, f.subRespondent, f.subDraft)
	wantIDs(t, "システムの所属", idsOf(t, f.app, s, qMem), f.memA, f.memColleague, f.memB)
	wantIDs(t, "システムの添付", idsOf(t, f.app, s, qObj), f.fileMember, f.fileOutsider)
}

// 所属の書き込みは、参加の所属か担当でなければ拒まれる（WITH CHECK）
func TestMemberCannotInsertIntoOtherParticipation(t *testing.T) {
	f := setup(t)
	m := as(f.member, false, false)
	_, err := f.app.Exec(m, `INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'member')`, uuid.New(), f.partB, f.newbie)
	if err == nil {
		t.Fatal("別の参加の所属を書けてしまった")
	}
	// 本人でも、関係のない参加に自分を入れることはできない
	if _, err := f.app.Exec(as(f.newbie, false, false), `INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'member')`, uuid.New(), f.partB, f.newbie); err == nil {
		t.Fatal("自分を関係のない参加に入れられてしまった")
	}
	// 同じ参加への追加は書ける
	if _, err := f.app.Exec(m, `INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'member')`, uuid.New(), f.partA, f.newbie); err != nil {
		t.Fatalf("自分の参加への追加: %v", err)
	}
}

// 改訂は提出と同じ範囲に従う（別の参加の改訂は、書き込みも読み取りもできない）
func TestMemberCannotWriteOtherRevision(t *testing.T) {
	f := setup(t)
	m := as(f.member, false, false)
	tag, err := f.app.Exec(m, `UPDATE revision SET data = '{}'::jsonb WHERE id = $1`, f.revB)
	if err != nil {
		t.Fatal(err)
	}
	if tag.RowsAffected() != 0 {
		t.Fatalf("別の参加の改訂を書き換えた: %d 件", tag.RowsAffected())
	}
}

// 添付は持ち主が見える。他人の添付は、見える提出から参照されていなければ見えない
func TestFileOwnerSeesOwnFile(t *testing.T) {
	f := setup(t)
	wantIDs(t, "持ち主の添付", idsOf(t, f.app, as(f.member, false, false), qObj), f.fileMember)
	wantIDs(t, "B の提出を見る人の添付", idsOf(t, f.app, as(f.outsider, false, false), qObj), f.fileOutsider)
}

// お知らせの添付は、受信箱の項目を持つ受け手だけが読める（12-FR-36）。ほかの人には見えない
func TestAnnouncementFileVisibleToRecipientOnly(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	fy, ann, item := uuid.New(), uuid.New(), uuid.New()
	must := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.owner.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	must(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 9303, '年度')`, fy)
	must(`INSERT INTO announcement (id, fiscal_year_id, sent_by, title, body, link, targets, recipient_count, created_at, sent_at, file_ids)
VALUES ($1, $2, $3, '説明会', '', '', '[]'::jsonb, 1, $4, $4, $5::jsonb)`, ann, fy, f.staffer, f.now, `["`+f.fileOutsider.String()+`"]`)
	must(`INSERT INTO inbox_item (id, person_id, kind, title, body, link, priority, source, created_at, announcement_id)
VALUES ($1, $2, 'notice', '説明会', '', '', 0, 'announcement', $3, $4)`, item, f.member, f.now, ann)
	wantIDs(t, "受け手が見る添付", idsOf(t, f.app, as(f.member, false, false), qObj), f.fileMember, f.fileOutsider)
	wantIDs(t, "ほかの人が見る添付", idsOf(t, f.app, as(f.newbie, false, false), qObj))
}

// 提出の流れ（下書き・提出）は、本人の主体で RLS の下でも通る
func TestSaveDraftAndSubmitUnderRLS(t *testing.T) {
	f := setup(t)
	ctx := as(f.member, false, false)
	svc := &app.Service{Store: pg.NewStore(tx.NewRunner(f.app)), Events: nopEvents{}, Now: func() time.Time { return f.now }}

	draft, err := svc.SaveDraft(ctx, f.member, f.subDraft, 1, json.RawMessage(`{"name":"模擬店"}`), nil)
	if err != nil || draft.Status != domain.StatusDraft {
		t.Fatalf("下書き: %+v %v", draft, err)
	}
	sub, err := svc.Submit(ctx, f.member, f.subDraft, draft.Version)
	if err != nil || sub.Status != domain.StatusSubmitted {
		t.Fatalf("提出: %+v %v", sub, err)
	}
	revs, err := svc.Revisions(ctx, f.subDraft)
	if err != nil || len(revs) != 1 {
		t.Fatalf("改訂: %+v %v", revs, err)
	}
	// 別の参加の人には、同じ提出は見えず、操作も拒まれる
	if _, err := svc.SaveDraft(as(f.outsider, false, false), f.outsider, f.subDraft, sub.Version, json.RawMessage(`{}`), nil); err == nil {
		t.Fatal("無関係の人が下書きを保存できた")
	}
}

type nopEvents struct{}

func (nopEvents) Publish(context.Context, string, uuid.UUID, any) error { return nil }

// 提出の前の確認の記録は、その改訂が見える人にだけ見える（11-FR-85）。書くのは改訂を見られる人だけ。
func TestRevisionConfirmationFollowsRevision(t *testing.T) {
	f := setup(t)
	const qRC = `SELECT revision_id FROM revision_confirmation`
	// 参加 A の改訂に、代表者（member）の記録。参加 B の改訂に、outsider の記録
	for _, c := range []struct{ rev, person uuid.UUID }{{f.revA, f.member}, {f.revB, f.outsider}} {
		if _, err := f.owner.Exec(context.Background(), `INSERT INTO revision_confirmation (revision_id, person_id, roles, pledges, confirmed_at)
VALUES ($1, $2, '{representative}', '{宣誓}', $3)`, c.rev, c.person, f.now); err != nil {
			t.Fatal(err)
		}
	}
	wantIDs(t, "参加 A の人には、A の改訂の記録だけ", idsOf(t, f.app, as(f.member, false, false), qRC), f.revA)
	wantIDs(t, "参加 B の人には、B の改訂の記録だけ", idsOf(t, f.app, as(f.outsider, false, false), qRC), f.revB)
	wantIDs(t, "関係のない人には見えない", idsOf(t, f.app, as(f.newbie, false, false), qRC))
	wantIDs(t, "スタッフには全部", idsOf(t, f.app, as(f.staffer, true, false), qRC), f.revA, f.revB)
	// 別の参加の改訂に、記録を書けない
	if _, err := f.app.Exec(as(f.member, false, false), `INSERT INTO revision_confirmation (revision_id, person_id, roles, pledges, confirmed_at)
VALUES ($1, $2, '{member}', '{}', $3)`, f.revB, f.member, f.now); err == nil {
		t.Fatal("別の参加の改訂に確認の記録を書けてしまった")
	}
}
