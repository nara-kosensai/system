package app_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"testing"

	"github.com/google/uuid"
)

// 審査の1本の流れを HTTP で通す（11-FR-31・40・41 の、返して直して再提出する流れ）:
// 提出 → 担当教員が指摘を付けて差し戻す → 直していない間は再提出できない → 団体が「直した」→ 再提出 → 担当教員・学生主事が承認。
func TestReviewFlowReturnFixResubmitApproveHTTP(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	ts, exec, _ := goAuthServerEnv(t, false, map[string]string{"ENC_KEYS_SENSITIVE": "k1:" + key})

	for _, u := range []struct{ email, name string }{
		{"rep@example.test", "代表"}, {"teacher@example.test", "担当教員"}, {"officer@example.test", "学生主事"},
	} {
		exec(`INSERT INTO users (email, name, activated_at) VALUES ($1, $2, now() - interval '1 hour')`, u.email, u.name)
	}
	fy, dept, orgA := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9302, '流れの年度', true)`, fy)
	exec(`INSERT INTO department (id, name) VALUES ($1, '所管')`, dept)
	exec(`INSERT INTO role_assignment (fiscal_year_id, role, person_id) SELECT $1, 'officer', id FROM person WHERE email = 'officer@example.test'`, fy)
	exec(`INSERT INTO organization (id, name, kind) VALUES ($1, 'テスト団体B', 'club')`, orgA)
	part := uuid.New()
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, status) VALUES ($1, $2, $3, 'exhibit', 'B企画', 'confirmed')`, part, orgA, fy)
	exec(`INSERT INTO membership (id, participation_id, person_id, role) SELECT gen_random_uuid(), $1, id, 'representative' FROM person WHERE email = 'rep@example.test'`, part)
	exec(`INSERT INTO participation_advisor (participation_id, person_id, fiscal_year_id) SELECT $1, id, $2 FROM person WHERE email = 'teacher@example.test'`, part, fy)

	tpl, ver, req := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, '誓約', now())`, tpl)
	exec(`INSERT INTO form_version (id, template_id, number, schema, ui_schema, published_at) VALUES ($1, $2, 1, '{"type":"object","properties":{"name":{"type":"string"}}}'::jsonb, '{}'::jsonb, now())`, ver, tpl)
	exec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, due_at, status, created_at, late_policy, show_respondent, respondent_scope)
VALUES ($1, $2, '誓約書', $3, true, now() + interval '3 days', 'published', now(), 'reject', true, 'participation')`, req, fy, ver)
	exec(`INSERT INTO review_stage (requirement_id, position, role, pass_rule, deadline_business_days) VALUES ($1, 1, 'supervising_teacher', 'one', 3), ($1, 2, 'officer', 'one', 2)`, req)

	sub, rev := uuid.New(), uuid.New()
	exec(`INSERT INTO submission (id, participation_id, requirement_id, status, reason, current_stage, late, draft, draft_file_ids, version, updated_at, submitted_at)
VALUES ($1, $2, $3, 'submitted', '', 0, false, '{"name":"誓約"}'::jsonb, '[]'::jsonb, 2, now(), now())`, sub, part, req)
	exec(`INSERT INTO revision (id, submission_id, number, data, submitted_by, submitted_at) SELECT $1, $2, 1, '{"name":"誓約"}'::jsonb, id, now() FROM person WHERE email = 'rep@example.test'`, rev, sub)

	login := func(email string) *client {
		c := newClient(t, ts)
		c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": email})
		return c
	}
	rep, teacher, officer := login("rep@example.test"), login("teacher@example.test"), login("officer@example.test")
	subPath := "/api/v1/submissions/" + sub.String()

	// 応答の提出（status と version）を読む
	state := func(r wsReply) (string, int) {
		t.Helper()
		var m map[string]any
		if err := json.Unmarshal(r.body, &m); err != nil || r.status != 200 {
			t.Fatalf("提出の応答（%d）: %s", r.status, r.body)
		}
		return m["status"].(string), int(m["version"].(float64))
	}
	ifMatch := func(v int) map[string]string {
		return map[string]string{"If-Match": `"` + strconv.Itoa(v) + `"`}
	}

	// 1. 担当教員が、項目に指摘を付けて差し戻す
	r := wsCall(t, teacher, "POST", subPath+"/comments", nil, map[string]any{"pointer": "/name", "body": "名前を直してください"})
	if r.status != 201 {
		t.Fatalf("指摘を付けられない（%d）: %s", r.status, r.body)
	}
	// 審査を開く（提出 → 審査中）
	_, v := state(wsCall(t, teacher, "POST", subPath+"/review", ifMatch(2), nil))
	st, v := state(wsCall(t, teacher, "POST", subPath+"/reviews", ifMatch(v), map[string]any{"decision": "return", "reason": "直してください"}))
	if st != "returned" {
		t.Fatalf("差し戻しの後の状態が returned でない: %s", st)
	}

	// 2. 直していないあいだは、再提出できない
	if r := wsCall(t, rep, "POST", subPath+"/submit", ifMatch(v), nil); r.status == 200 {
		t.Fatalf("直していないのに再提出できた: %s", r.body)
	}

	// 3. 団体が「直した」を押す（指摘の一覧から）
	cs := wsRows(t, wsCall(t, rep, "GET", subPath+"/comments", nil, nil))
	fixed := 0
	for _, c := range cs {
		if c["pointer"] == "/name" && c["parentId"] == nil {
			if r := wsCall(t, rep, "POST", "/api/v1/comments/"+c["id"].(string)+"/resolve", nil, nil); r.status != 204 {
				t.Fatalf("「直した」が通らない（%d）: %s", r.status, r.body)
			}
			fixed++
		}
	}
	if fixed != 1 {
		t.Fatalf("直す指摘が見つからない（%d 件）", fixed)
	}

	// 4. 直し終えたので、再提出できる
	st, v = state(wsCall(t, rep, "POST", subPath+"/submit", ifMatch(v), nil))
	if st != "submitted" {
		t.Fatalf("再提出の後の状態が submitted でない: %s", st)
	}

	// 5. 担当教員が承認し、学生主事が承認すると、承認済みになる
	_, v = state(wsCall(t, teacher, "POST", subPath+"/review", ifMatch(v), nil))
	st, v = state(wsCall(t, teacher, "POST", subPath+"/reviews", ifMatch(v), map[string]any{"decision": "approve"}))
	if st == "approved" {
		t.Fatalf("担当教員の承認だけで全体が承認済みになった")
	}
	st, _ = state(wsCall(t, officer, "POST", subPath+"/reviews", ifMatch(v), map[string]any{"decision": "approve"}))
	if st != "approved" {
		t.Fatalf("学生主事の承認の後の状態が approved でない: %s", st)
	}
}
