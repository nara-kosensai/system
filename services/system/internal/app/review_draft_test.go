package app_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// 審査の担当の自由化（11-FR-11）と、段の中で共有する審査の下書き（11-FR-37〜39）を、HTTP で確かめる。
// 段 1 は、作った担当 A・B（通過条件 all。B は構成員でもある）。段 2 は主事。

// draftEnv は下書きの試験の材料。
type draftEnv struct {
	fy, sub, part, req         uuid.UUID
	roleKey                    string
	rep, member, a, b, officer *client
	teacher, outsider, admin   *client
	ids                        map[string]string // 人の名前 → ID
}

// setupDraftEnv は段 1 に担当 A・B（all）、段 2 に主事を持つ、審査中の提出を一つ作る。
func setupDraftEnv(t *testing.T) *draftEnv {
	t.Helper()
	ts, exec := goAuthServer(t)
	for _, u := range []struct{ email, name string }{
		{"rep@example.test", "代表"}, {"member@example.test", "構成員"}, {"reviewa@example.test", "審査A"},
		{"reviewb@example.test", "審査B"}, {"officer@example.test", "学生主事"}, {"teacher@example.test", "担当教員"},
		{"outsider@example.test", "ほかの人"},
	} {
		exec(`INSERT INTO users (email, name, activated_at) VALUES ($1, $2, now() - interval '1 hour')`, u.email, u.name)
	}
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)
	login := func(email string) *client {
		c := newClient(t, ts)
		c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": email})
		return c
	}
	e := &draftEnv{ids: map[string]string{}}
	e.admin = login("admin@example.test")

	// 審査の担当を、管理者が API で作る（名前は前後の空白を除く）
	r := wsCall(t, e.admin, "POST", "/api/v1/reviewer-roles", nil, map[string]any{"name": "  模擬店担当者  "})
	if r.status != 201 {
		t.Fatalf("担当の作成: %d %s", r.status, r.body)
	}
	role := draftObj(t, r)
	if role["name"] != "模擬店担当者" || role["assignable"] != true || role["inUse"] != false {
		t.Fatalf("作った担当: %v", role)
	}
	e.roleKey = role["key"].(string)

	e.fy, e.part, e.req = uuid.New(), uuid.New(), uuid.New()
	orgA := uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9302, '下書きの年度', true)`, e.fy)
	exec(`INSERT INTO organization (id, name, kind) VALUES ($1, 'テスト団体B', 'club')`, orgA)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, status) VALUES ($1, $2, $3, 'exhibit', 'B企画', 'confirmed')`, e.part, orgA, e.fy)
	exec(`INSERT INTO membership (id, participation_id, person_id, role) SELECT gen_random_uuid(), $1, id, 'representative' FROM person WHERE email = 'rep@example.test'`, e.part)
	exec(`INSERT INTO membership (id, participation_id, person_id, role) SELECT gen_random_uuid(), $1, id, 'member' FROM person WHERE email = 'member@example.test'`, e.part)
	// 審査者 B は団体の構成員でもある（公開したコメントは審査の側になる。決まり6）
	exec(`INSERT INTO membership (id, participation_id, person_id, role) SELECT gen_random_uuid(), $1, id, 'member' FROM person WHERE email = 'reviewb@example.test'`, e.part)
	exec(`INSERT INTO participation_advisor (participation_id, person_id, fiscal_year_id) SELECT $1, id, $2 FROM person WHERE email = 'teacher@example.test'`, e.part, e.fy)
	exec(`INSERT INTO role_assignment (fiscal_year_id, role, person_id) SELECT $1, 'officer', id FROM person WHERE email = 'officer@example.test'`, e.fy)
	exec(`INSERT INTO role_assignment (fiscal_year_id, role, person_id) SELECT $1, $2, id FROM person WHERE email IN ('reviewa@example.test', 'reviewb@example.test')`, e.fy, e.roleKey)

	tpl, ver := uuid.New(), uuid.New()
	exec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, '模擬店届', now())`, tpl)
	exec(`INSERT INTO form_version (id, template_id, number, schema, ui_schema, published_at) VALUES ($1, $2, 1, '{"type":"object","properties":{"name":{"type":"string"}}}'::jsonb, '{}'::jsonb, now())`, ver, tpl)
	exec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, due_at, status, created_at, late_policy, show_respondent, respondent_scope)
VALUES ($1, $2, '模擬店届', $3, true, now() + interval '3 days', 'published', now(), 'reject', true, 'participation')`, e.req, e.fy, ver)
	exec(`INSERT INTO review_stage (requirement_id, position, role, pass_rule, deadline_business_days) VALUES ($1, 1, $2, 'all', 3), ($1, 2, 'officer', 'one', 2)`, e.req, e.roleKey)

	sub, rev := uuid.New(), uuid.New()
	e.sub = sub
	exec(`INSERT INTO submission (id, participation_id, requirement_id, status, reason, current_stage, late, draft, draft_file_ids, version, updated_at, submitted_at, stage_started_at, reviewer_draft)
VALUES ($1, $2, $3, 'reviewing', '', 1, false, '{"name":"模擬店"}'::jsonb, '[]'::jsonb, 2, now(), now(), now(), '{"note":"書きかけ"}'::jsonb)`, sub, e.part, e.req)
	exec(`INSERT INTO revision (id, submission_id, number, data, submitted_by, submitted_at) SELECT $1, $2, 1, '{"name":"模擬店"}'::jsonb, id, now() FROM person WHERE email = 'rep@example.test'`, rev, sub)

	e.rep, e.member = login("rep@example.test"), login("member@example.test")
	e.a, e.b = login("reviewa@example.test"), login("reviewb@example.test")
	e.officer, e.teacher, e.outsider = login("officer@example.test"), login("teacher@example.test"), login("outsider@example.test")
	for name, c := range map[string]*client{"審査A": e.a, "審査B": e.b, "代表": e.rep, "管理者": e.admin} {
		me := draftObj(t, wsCall(t, c, "GET", "/api/v1/me", nil, nil))
		e.ids[name] = fmt.Sprint(me["id"])
	}
	return e
}

// draftObj は応答の本文を一件の map にする（失敗なら t.Fatal）。
func draftObj(t *testing.T, r wsReply) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.body, &m); err != nil {
		t.Fatalf("応答の形（%d）: %s", r.status, r.body)
	}
	return m
}

// problemType は問題の応答の type の末尾（例: reviewer-role-name-taken）を返す。
func problemType(r wsReply) string {
	var m map[string]any
	_ = json.Unmarshal(r.body, &m)
	t, _ := m["type"].(string)
	return t[strings.LastIndex(t, "/")+1:]
}

func TestReviewerRolesHTTP(t *testing.T) {
	e := setupDraftEnv(t)
	// 決まった担当が先、あとは作った順。担当教員は割り当てられない
	list := wsRows(t, wsCall(t, e.admin, "GET", "/api/v1/reviewer-roles", nil, nil))
	if len(list) < 3 || list[0]["builtin"] != true || list[1]["builtin"] != true || list[2]["key"] != e.roleKey {
		t.Fatalf("担当の並び: %v", list)
	}
	for _, row := range list[:2] {
		if (row["key"] == "supervising_teacher") != (row["assignable"] == false) {
			t.Fatalf("担当教員だけ割り当てられない: %v", row)
		}
	}
	if r := wsCall(t, e.admin, "POST", "/api/v1/reviewer-roles", nil, map[string]any{"name": "模擬店担当者"}); r.status != 409 || problemType(r) != "reviewer-role-name-taken" {
		t.Fatalf("名前の重複: %d %s", r.status, r.body)
	}
	if r := wsCall(t, e.admin, "POST", "/api/v1/reviewer-roles", nil, map[string]any{"name": "   "}); r.status != 400 || problemType(r) != "invalid-role-name" {
		t.Fatalf("空の名前: %d %s", r.status, r.body)
	}
	if r := wsCall(t, e.admin, "PUT", "/api/v1/reviewer-roles/officer", nil, map[string]any{"name": "主事"}); r.status != 409 || problemType(r) != "reviewer-role-builtin" {
		t.Fatalf("決まった担当の名前の変更: %d %s", r.status, r.body)
	}
	if r := wsCall(t, e.admin, "DELETE", "/api/v1/reviewer-roles/officer", nil, nil); r.status != 409 || problemType(r) != "reviewer-role-builtin" {
		t.Fatalf("決まった担当の削除: %d %s", r.status, r.body)
	}
	// 段で使っている担当は消せない（外部キーの違反で判る）
	if r := wsCall(t, e.admin, "DELETE", "/api/v1/reviewer-roles/"+e.roleKey, nil, nil); r.status != 409 || problemType(r) != "reviewer-role-in-use" {
		t.Fatalf("段で使っている担当の削除: %d %s", r.status, r.body)
	}
	// 名前を変えられる（段で使っていても）。使っていない担当は消せる
	if r := wsCall(t, e.admin, "PUT", "/api/v1/reviewer-roles/"+e.roleKey, nil, map[string]any{"name": "模擬店の担当"}); r.status != 200 || draftObj(t, r)["name"] != "模擬店の担当" {
		t.Fatalf("名前の変更: %d %s", r.status, r.body)
	}
	tmp := draftObj(t, wsCall(t, e.admin, "POST", "/api/v1/reviewer-roles", nil, map[string]any{"name": "展示担当者"}))
	if r := wsCall(t, e.admin, "DELETE", "/api/v1/reviewer-roles/"+tmp["key"].(string), nil, nil); r.status != 204 {
		t.Fatalf("使っていない担当の削除: %d %s", r.status, r.body)
	}
	// 複数人の割り当て（全部置き換え）
	fy := e.fy.String()
	if r := wsCall(t, e.admin, "PUT", "/api/v1/fiscal-years/"+fy+"/role-assignments/"+e.roleKey, nil, map[string]any{"personIds": []string{e.ids["審査A"], e.ids["審査B"]}}); r.status != 204 {
		t.Fatalf("担当の割り当て: %d %s", r.status, r.body)
	}
	got := draftObj(t, wsCall(t, e.admin, "GET", "/api/v1/fiscal-years/"+fy+"/role-assignments/"+e.roleKey+"/list", nil, nil))
	if ids, _ := got["personIds"].([]any); len(ids) != 2 {
		t.Fatalf("割り当ての人数: %v", got)
	}
}

func TestReviewDraftsFlowHTTP(t *testing.T) {
	e := setupDraftEnv(t)
	drafts := "/api/v1/submissions/" + e.sub.String() + "/review-drafts"
	ifMatch := func(v int) map[string]string { return map[string]string{"If-Match": fmt.Sprintf(`"%d"`, v)} }

	// 担当 A がコメントの下書きを足す（作ったのは A）
	r := wsCall(t, e.a, "POST", drafts, nil, map[string]any{"kind": "comment", "pointer": "/amount", "body": "金額を確認してください"})
	if r.status != 201 {
		t.Fatalf("下書きの作成: %d %s", r.status, r.body)
	}
	first := draftObj(t, r)
	if first["version"] != float64(1) || len(first["segments"].([]any)) != 1 {
		t.Fatalf("作った下書き: %v", first)
	}
	draftID := first["id"].(string)

	// 担当 B は同じ下書きを見て、書き換える。部分ごとの書いた人が分かれる
	list := draftObj(t, wsCall(t, e.b, "GET", drafts, nil, nil))
	if list["canEdit"] != true || list["stagePosition"] != float64(1) || len(list["items"].([]any)) != 1 {
		t.Fatalf("担当 B の一覧: %v", list)
	}
	r = wsCall(t, e.b, "PUT", "/api/v1/review-drafts/"+draftID, ifMatch(1), map[string]any{"body": "金額を確認してください。領収書も確認"})
	if r.status != 200 {
		t.Fatalf("担当 B の書き換え: %d %s", r.status, r.body)
	}
	edited := draftObj(t, r)
	segs := edited["segments"].([]any)
	if len(segs) != 2 || segs[0].(map[string]any)["name"] != "審査A" || segs[0].(map[string]any)["mine"] != false ||
		segs[1].(map[string]any)["name"] != "審査B" || segs[1].(map[string]any)["mine"] != true || edited["version"] != float64(2) {
		t.Fatalf("部分ごとの書いた人: %v", edited)
	}
	// 読んだ版と違えば 412（担当 A の古い版）
	if r := wsCall(t, e.a, "PUT", "/api/v1/review-drafts/"+draftID, ifMatch(1), map[string]any{"body": "古い内容"}); r.status != 412 || problemType(r) != "version-mismatch" {
		t.Fatalf("版の食い違い: %d %s", r.status, r.body)
	}
	// 段 2 の主事・提出者・ほかの人には、下書きは 404（存在を隠す）。管理者は見るだけ
	for name, c := range map[string]*client{"主事": e.officer, "代表": e.rep, "ほかの人": e.outsider, "担当教員": e.teacher} {
		if r := wsCall(t, c, "GET", drafts, nil, nil); r.status != 404 {
			t.Fatalf("%s に下書きが見えた: %d %s", name, r.status, r.body)
		}
	}
	if r := wsCall(t, e.officer, "POST", drafts, nil, map[string]any{"kind": "comment", "body": "主事の書き込み"}); r.status != 404 {
		t.Fatalf("段 2 の主事が書けた: %d %s", r.status, r.body)
	}
	adminList := draftObj(t, wsCall(t, e.admin, "GET", drafts, nil, nil))
	if adminList["canEdit"] != false || len(adminList["items"].([]any)) != 1 {
		t.Fatalf("管理者の一覧: %v", adminList)
	}

	// 理由の下書きは段に一つ。二つ目は版の食い違いと同じく 412
	r = wsCall(t, e.a, "POST", drafts, nil, map[string]any{"kind": "reason", "body": "金額の根拠が不足しています"})
	if r.status != 201 {
		t.Fatalf("理由の下書き: %d %s", r.status, r.body)
	}
	if r := wsCall(t, e.b, "POST", drafts, nil, map[string]any{"kind": "reason", "body": "二つ目"}); r.status != 412 {
		t.Fatalf("理由の下書きが二つ書けた: %d %s", r.status, r.body)
	}
	// 理由の下書きを B が直す（部分ごとの書いた人は、理由を書いた人の別々）
	list = draftObj(t, wsCall(t, e.b, "GET", drafts, nil, nil))
	var reasonDraft map[string]any
	for _, it := range list["items"].([]any) {
		if it.(map[string]any)["kind"] == "reason" {
			reasonDraft = it.(map[string]any)
		}
	}
	if reasonDraft == nil {
		t.Fatalf("理由の下書きが一覧にない: %v", list)
	}
	r = wsCall(t, e.b, "PUT", "/api/v1/review-drafts/"+reasonDraft["id"].(string), ifMatch(1), map[string]any{"body": "金額の根拠が不足しています。内訳を添付してください"})
	if r.status != 200 {
		t.Fatalf("理由の書き換え: %d %s", r.status, r.body)
	}

	// 審査者 B も、判断を待たずに公開できるコメントを足す（構成員でもある審査者の公開コメント）
	if r := wsCall(t, e.b, "POST", drafts, nil, map[string]any{"kind": "comment", "body": "全体の意見"}); r.status != 201 {
		t.Fatalf("B のコメントの下書き: %d %s", r.status, r.body)
	}

	// 担当 A が承認する。通過条件 all なので段は通らず、下書きも審査者の書きかけも残る
	if r := wsCall(t, e.a, "POST", "/api/v1/submissions/"+e.sub.String()+"/reviews", ifMatch(2), map[string]any{"decision": "approve"}); r.status != 200 {
		t.Fatalf("担当 A の承認: %d %s", r.status, r.body)
	}
	if n := len(draftObj(t, wsCall(t, e.a, "GET", drafts, nil, nil))["items"].([]any)); n != 3 {
		t.Fatalf("通らない承認のあとで下書きが残っていない: %d", n)
	}
	rc := draftObj(t, wsCall(t, e.a, "GET", "/api/v1/submissions/"+e.sub.String()+"/review-context", nil, nil))
	if rc["reviewerData"].(map[string]any)["note"] != "書きかけ" {
		t.Fatalf("通らない承認で審査者の書きかけが消えた: %v", rc["reviewerData"])
	}

	// 担当 B が差し戻す（段が終わる）。下書きのコメントは作った順に公開され、理由の下書きは公開せず消える
	r = wsCall(t, e.b, "POST", "/api/v1/submissions/"+e.sub.String()+"/reviews", ifMatch(3),
		map[string]any{"decision": "return", "reason": "金額の根拠が不足しています。内訳を添付してください"})
	if r.status != 200 {
		t.Fatalf("担当 B の差し戻し: %d %s", r.status, r.body)
	}
	if st := draftObj(t, wsCall(t, e.admin, "GET", "/api/v1/submissions/"+e.sub.String(), nil, nil))["status"]; st != "returned" {
		t.Fatalf("差し戻しの状態: %v", st)
	}
	if n := len(draftObj(t, wsCall(t, e.a, "GET", drafts, nil, nil))["items"].([]any)); n != 0 {
		t.Fatalf("段が終わったあとに下書きが残った: %d", n)
	}

	// 理由の部分ごとの書いた人は、審査者の画面で名前つき
	rc = draftObj(t, wsCall(t, e.a, "GET", "/api/v1/submissions/"+e.sub.String()+"/review-context", nil, nil))
	reviews := rc["reviews"].([]any)
	reason := reviews[0].(map[string]any)["reasonSegments"].([]any)
	if len(reason) != 2 || reason[0].(map[string]any)["name"] != "審査A" || reason[1].(map[string]any)["name"] != "審査B" {
		t.Fatalf("理由の部分ごとの書いた人: %v", reviews[0])
	}

	// 提出者（代表）には、審査の側のコメントの書いた人が出ない。審査者 A には出る
	rows := wsRows(t, wsCall(t, e.rep, "GET", "/api/v1/submissions/"+e.sub.String()+"/comments", nil, nil))
	if len(rows) != 2 {
		t.Fatalf("公開したコメントの数: %v", rows)
	}
	for _, row := range rows {
		if row["authorSide"] != "reviewer" {
			t.Fatalf("審査の側でないコメント: %v", row)
		}
		for _, k := range []string{"authorId", "authorName", "segments"} {
			if _, ok := row[k]; ok {
				t.Fatalf("提出者に審査者の %s が出た: %v", k, row)
			}
		}
	}
	rowsA := wsRows(t, wsCall(t, e.a, "GET", "/api/v1/submissions/"+e.sub.String()+"/comments", nil, nil))
	if len(rowsA) != 2 || rowsA[0]["body"] != "金額を確認してください。領収書も確認" || rowsA[0]["authorId"] != e.ids["審査A"] ||
		rowsA[0]["authorName"] != "審査A" || len(rowsA[0]["segments"].([]any)) != 2 {
		t.Fatalf("審査者 A に見えるコメント: %v", rowsA)
	}
	// 構成員でもある審査者 B の公開コメントは、審査の側（名前は審査者に見える）
	if rowsA[1]["body"] != "全体の意見" || rowsA[1]["authorSide"] != "reviewer" || rowsA[1]["authorName"] != "審査B" {
		t.Fatalf("構成員でもある審査者の公開コメント: %v", rowsA[1])
	}
}

func TestBulkApproveRefusedWithDraftsHTTP(t *testing.T) {
	e := setupDraftEnv(t)
	drafts := "/api/v1/submissions/" + e.sub.String() + "/review-drafts"
	if r := wsCall(t, e.a, "POST", drafts, nil, map[string]any{"kind": "comment", "body": "見ていない指摘"}); r.status != 201 {
		t.Fatalf("下書き: %d %s", r.status, r.body)
	}
	bulk := draftObj(t, wsCall(t, e.admin, "POST", "/api/v1/reviews/bulk-approve", nil, map[string]any{"submissionIds": []string{e.sub.String()}}))
	items := bulk["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["ok"] != false || items[0].(map[string]any)["error"] != "review-drafts-exist" {
		t.Fatalf("下書きのある提出の一括承認: %v", bulk)
	}
}
