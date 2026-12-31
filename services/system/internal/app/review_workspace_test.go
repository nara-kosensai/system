package app_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// 審査の口（SPEC-11 11-FR-30〜34）の見え方を、HTTP で確かめる。
// 担当でない人には、提出の材料・審査者の名前・判断の履歴が出ないこと。担当教員は審査できること。

func TestReviewWorkspaceAuthorizationHTTP(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	ts, exec, _ := goAuthServerEnv(t, false, map[string]string{"ENC_KEYS_SENSITIVE": "k1:" + key})

	for _, u := range []struct{ email, name string }{
		{"rep@example.test", "代表"}, {"member1@example.test", "構成員一"}, {"teacher@example.test", "担当教員"},
		{"officer@example.test", "学生主事"}, {"outsider@example.test", "ほかの人"},
	} {
		exec(`INSERT INTO users (email, name, activated_at) VALUES ($1, $2, now() - interval '1 hour')`, u.email, u.name)
	}
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)

	fy, dept, orgA := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9301, '審査年度', true)`, fy)
	exec(`INSERT INTO department (id, name) VALUES ($1, '所管')`, dept)
	exec(`INSERT INTO role_assignment (fiscal_year_id, role, person_id) SELECT $1, 'officer', id FROM person WHERE email = 'officer@example.test'`, fy)
	exec(`INSERT INTO organization (id, name, kind) VALUES ($1, 'テスト団体A', 'club')`, orgA)
	part := uuid.New()
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, status) VALUES ($1, $2, $3, 'exhibit', 'A企画', 'confirmed')`, part, orgA, fy)
	exec(`INSERT INTO membership (id, participation_id, person_id, role) SELECT gen_random_uuid(), $1, id, 'representative' FROM person WHERE email = 'rep@example.test'`, part)
	exec(`INSERT INTO membership (id, participation_id, person_id, role) SELECT gen_random_uuid(), $1, id, 'member' FROM person WHERE email = 'member1@example.test'`, part)
	exec(`INSERT INTO participation_advisor (participation_id, person_id, fiscal_year_id) SELECT $1, id, $2 FROM person WHERE email = 'teacher@example.test'`, part, fy)

	tpl, ver, req := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, '誓約', now())`, tpl)
	exec(`INSERT INTO form_version (id, template_id, number, schema, ui_schema, published_at) VALUES ($1, $2, 1, '{"type":"object","properties":{"name":{"type":"string"}}}'::jsonb, '{}'::jsonb, now())`, ver, tpl)
	exec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, due_at, status, created_at, late_policy, show_respondent, respondent_scope)
VALUES ($1, $2, '誓約書', $3, true, now() + interval '3 days', 'published', now(), 'reject', true, 'participation')`, req, fy, ver)
	exec(`INSERT INTO review_stage (requirement_id, position, role, pass_rule, deadline_business_days) VALUES ($1, 1, 'supervising_teacher', 'one', 3), ($1, 2, 'officer', 'one', 2)`, req)

	sub, rev := uuid.New(), uuid.New()
	exec(`INSERT INTO submission (id, participation_id, requirement_id, status, reason, current_stage, late, draft, draft_file_ids, version, updated_at, submitted_at, reviewer_draft)
VALUES ($1, $2, $3, 'submitted', '', 0, false, '{"name":"誓約"}'::jsonb, '[]'::jsonb, 2, now(), now(), '{"note":"書きかけ"}'::jsonb)`, sub, part, req)
	exec(`INSERT INTO revision (id, submission_id, number, data, submitted_by, submitted_at) SELECT $1, $2, 1, '{"name":"誓約"}'::jsonb, id, now() FROM person WHERE email = 'rep@example.test'`, rev, sub)
	exec(`INSERT INTO comment (id, revision_id, pointer, author_id, body, created_at)
SELECT gen_random_uuid(), $1, NULL, id, '団体の確認', now() FROM person WHERE email = 'member1@example.test'`, rev)
	exec(`INSERT INTO comment (id, revision_id, pointer, author_id, body, created_at)
SELECT gen_random_uuid(), $1, NULL, id, '教員の確認', now() FROM person WHERE email = 'teacher@example.test'`, rev)

	login := func(email string) *client {
		c := newClient(t, ts)
		c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": email})
		return c
	}
	rep, member, teacher, officer, outsider := login("rep@example.test"), login("member1@example.test"), login("teacher@example.test"), login("officer@example.test"), login("outsider@example.test")
	admin := login("admin@example.test")
	subPath := "/api/v1/submissions/" + sub.String()

	obj := func(r wsReply) map[string]any {
		t.Helper()
		var m map[string]any
		if err := json.Unmarshal(r.body, &m); err != nil {
			t.Fatalf("応答の形（%d）: %s", r.status, r.body)
		}
		return m
	}

	// 担当でない人（構成員・ほかの人）には、審査の材料が 404（名前も判断の履歴も出ない）
	for name, c := range map[string]*client{"構成員": member, "代表": rep, "ほかの人": outsider} {
		if r := wsCall(t, c, "GET", subPath+"/review-context", nil, nil); r.status != 404 {
			t.Fatalf("%s に審査の材料が見えた: %d %s", name, r.status, r.body)
		}
	}
	// 担当でない人の提出の一覧の応答に、審査者の名前は出ない
	for name, c := range map[string]*client{"代表": rep, "ほかの人": outsider} {
		r := wsCall(t, c, "GET", subPath+"/comments", nil, nil)
		if name == "ほかの人" {
			if r.status != 404 {
				t.Fatalf("ほかの人にコメントが見えた: %d", r.status)
			}
			continue
		}
		if r.status != 200 || strings.Contains(string(r.body), "担当教員") || strings.Contains(string(r.body), "学生主事") {
			t.Fatalf("代表に教員・主事の名前が出ている: %d %s", r.status, r.body)
		}
		for _, row := range wsRows(t, r) {
			if row["authorSide"] == "reviewer" {
				if _, named := row["authorName"]; named {
					t.Fatalf("代表に審査者の名前が出ている: %v", row)
				}
			}
		}
	}

	// 団体の人のコメント: 自分の側（構成員の名前）は見え、審査者の側の名前は出ない
	for _, row := range wsRows(t, wsCall(t, member, "GET", subPath+"/comments", nil, nil)) {
		switch row["body"] {
		case "団体の確認":
			if row["authorSide"] != "submitter" || row["authorName"] != "構成員一" || row["mine"] != true {
				t.Fatalf("自分の側のコメント: %v", row)
			}
		case "教員の確認":
			if row["authorSide"] != "reviewer" || row["authorName"] != nil {
				t.Fatalf("審査者の側の名前が団体の人に見えた: %v", row)
			}
		}
	}

	// 担当教員は審査の材料を読め、審査できる。判断の履歴・書きかけも見える
	rc := obj(wsCall(t, teacher, "GET", subPath+"/review-context", nil, nil))
	if rc["canReview"] != true || rc["currentStage"] != float64(1) || rc["reviewerData"] == nil {
		t.Fatalf("担当教員の審査の材料: %v", rc)
	}
	if rc["submittedByName"] != "代表" {
		t.Fatalf("提出者の名前: %v", rc["submittedByName"])
	}

	// 学生主事は二段目の担当。読めるが、今の段（一段目）の審査はできない
	if rc := obj(wsCall(t, officer, "GET", subPath+"/review-context", nil, nil)); rc["canReview"] != false {
		t.Fatalf("二段目の担当が一段目を審査できると出た: %v", rc)
	}
	// 管理者は読める
	if r := wsCall(t, admin, "GET", subPath+"/review-context", nil, nil); r.status != 200 {
		t.Fatalf("管理者の審査の材料: %d", r.status)
	}

	// 審査待ち: 担当教員には一件、ほかの人には出ない。概要の審査者フラグも
	sum := obj(wsCall(t, teacher, "GET", "/api/v1/me/review-summary", nil, nil))
	if sum["reviewer"] != true || sum["pending"] != float64(1) {
		t.Fatalf("担当教員の概要: %v", sum)
	}
	if sum := obj(wsCall(t, rep, "GET", "/api/v1/me/review-summary", nil, nil)); sum["reviewer"] != false || sum["pending"] != float64(0) {
		t.Fatalf("代表の概要: %v", sum)
	}
	if rows := wsRows(t, wsCall(t, teacher, "GET", "/api/v1/me/reviews", nil, nil)); len(rows) != 1 || rows[0]["submissionId"] != sub.String() {
		t.Fatalf("担当教員の審査待ち: %v", rows)
	}
	if rows := wsRows(t, wsCall(t, outsider, "GET", "/api/v1/me/reviews", nil, nil)); len(rows) != 0 {
		t.Fatalf("関係のない人に審査待ちが出た: %v", rows)
	}

	// 一括承認: 担当でない学生主事（一段目の担当でない）は、提出を審査中にできない。承認も通らない
	bulk := wsCall(t, officer, "POST", "/api/v1/reviews/bulk-approve", nil, map[string]any{"submissionIds": []string{sub.String()}})
	if bulk.status != 200 {
		t.Fatalf("一括承認の応答: %d %s", bulk.status, bulk.body)
	}
	if rc := obj(wsCall(t, admin, "GET", subPath, nil, nil)); rc["status"] != "submitted" {
		t.Fatalf("担当でない人の一括承認で状態が変わった: %v", rc["status"])
	}

	exec(`INSERT INTO revision (id, submission_id, number, data, submitted_by, submitted_at) SELECT gen_random_uuid(), $1, 2, '{"name":"誓約二"}'::jsonb, id, now() FROM person WHERE email = 'rep@example.test'`, sub)
	// 版どうしの違いを見られるのは、審査の担当（どの段でも）と管理者だけ（11-FR-42）
	for _, c := range []struct {
		name string
		c    *client
		want int
	}{{"代表", rep, 403}, {"構成員", member, 403}, {"ほかの人", outsider, 404}, {"担当教員", teacher, 200}, {"学生主事", officer, 200}, {"管理者", admin, 200}} {
		if r := wsCall(t, c.c, "GET", subPath+"/diff?from=1&to=2", nil, nil); r.status != c.want {
			t.Fatalf("%s の版の比較: %d（期待 %d） %s", c.name, r.status, c.want, r.body)
		}
	}
}
