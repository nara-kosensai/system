package app_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// 団体のワークスペース（SPEC-10・11）の口の認可。他人の参加・ほかの回答者のアンケート・要配慮の値・
// 一般の構成員への名簿が漏れないことを、HTTP で確かめる。

// wsReply は応答の状態・本文・ヘッダー。
type wsReply struct {
	status int
	body   []byte
	hdr    http.Header
}

// wsCall は HTTP の要求を送る（配列の応答も読めるように、本文は生のまま返す）。
func wsCall(t *testing.T, c *client, method, path string, hdr map[string]string, body any) wsReply {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.ts.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		req.Header.Set("Origin", "http://localhost:3001")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := c.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return wsReply{status: res.StatusCode, body: raw, hdr: res.Header}
}

// wsRows は配列の応答を読む（1件ずつの map）。
func wsRows(t *testing.T, r wsReply) []map[string]any {
	t.Helper()
	var rows []map[string]any
	if err := json.Unmarshal(r.body, &rows); err != nil {
		t.Fatalf("配列の応答でない（%d）: %s", r.status, r.body)
	}
	return rows
}

// wsIDs は行の id の集合。
func wsIDs(rows []map[string]any) map[string]bool {
	out := map[string]bool{}
	for _, r := range rows {
		out[r["id"].(string)] = true
	}
	return out
}

func TestOrgWorkspaceAuthorizationHTTP(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{5}, 32))
	ts, exec, pool := goAuthServerEnv(t, false, map[string]string{"ENC_KEYS_SENSITIVE": "k1:" + key})

	// 人（users の行から person に写る）
	for _, u := range []struct{ email, name string }{
		{"rep@example.test", "代表"}, {"lead@example.test", "二人目の代表"}, {"member1@example.test", "構成員一"},
		{"respondent2@example.test", "構成員二"}, {"owner@example.test", "所管の職員"}, {"teacher@example.test", "担当教員"},
		{"officer@example.test", "学生主事"}, {"outsider@example.test", "ほかの人"}, {"other@example.test", "別の団体の代表"},
	} {
		exec(`INSERT INTO users (email, name, activated_at) VALUES ($1, $2, now() - interval '1 hour')`, u.email, u.name)
	}
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)
	// 旧 users の行がない人（招待のリンクで登録した人）
	legacyless := uuid.New()
	exec(`INSERT INTO person (id, email, display_name, affiliation, status, activated_at) VALUES ($1, 'legacy@example.test', '行のない人', 'student', 'active', now())`, legacyless)

	// 年度（今年と去年）・所管部門・職員の担当・学生主事
	fyNow, fyPast, dept := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9201, '今年度', true)`, fyNow)
	exec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 9200, '去年度')`, fyPast)
	exec(`INSERT INTO department (id, name) VALUES ($1, '所管部門')`, dept)
	exec(`INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position)
SELECT gen_random_uuid(), id, $1, $2, 'member' FROM person WHERE email = 'owner@example.test'`, fyNow, dept)
	exec(`INSERT INTO role_assignment (fiscal_year_id, role, person_id)
SELECT $1, 'officer', id FROM person WHERE email = 'officer@example.test'`, fyNow)

	// 団体と参加: P1（今年・A の企画。所管部門あり）、P2（去年・A）、P3（今年・B。別の団体の参加）
	orgA, orgB := uuid.New(), uuid.New()
	p1, p2, p3 := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO organization (id, name, kind) VALUES ($1, 'テスト団体A', 'club'), ($2, 'テスト団体B', 'club')`, orgA, orgB)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, owner_department_id) VALUES ($1, $2, $3, 'exhibit', 'A企画', $4)`, p1, orgA, fyNow, dept)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'stage', 'A去年の舞台')`, p2, orgA, fyPast)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', 'B他の参加')`, p3, orgB, fyNow)
	// 所属（代表は同じ参加に二つの役割。一人一行にまとめて返すことを確かめる）
	mem := func(part uuid.UUID, email, role string) {
		exec(`INSERT INTO membership (id, participation_id, person_id, role)
SELECT gen_random_uuid(), $1, id, $3 FROM person WHERE lower(email) = lower($2)`, part, email, role)
	}
	mem(p1, "rep@example.test", "representative")
	mem(p1, "rep@example.test", "cook")
	mem(p1, "lead@example.test", "representative")
	mem(p1, "member1@example.test", "member")
	mem(p1, "respondent2@example.test", "member")
	mem(p2, "rep@example.test", "representative")
	mem(p3, "other@example.test", "representative")
	exec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES (gen_random_uuid(), $1, $2, 'member')`, p2, legacyless)
	exec(`INSERT INTO participation_advisor (participation_id, person_id, fiscal_year_id)
SELECT $1, id, $2 FROM person WHERE email = 'teacher@example.test'`, p1, fyNow)

	// 様式（x-sensitive の項目を一つ持つ。今は普通の項目）と、要件: R1（書類・公開）、R2（アンケート・回答者ごと・公開）、R3（未公開）
	tpl, ver := uuid.New(), uuid.New()
	schema := `{"type":"object","required":["name","members"],"properties":{
"name":{"type":"string","minLength":1},
"members":{"type":"array","items":{"type":"object","required":["name"],"properties":{"name":{"type":"string"}}}},
"medical":{"type":"string","x-sensitive":true}}}`
	exec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, '試験の様式', now())`, tpl)
	exec(`INSERT INTO form_version (id, template_id, number, schema, ui_schema, published_at) VALUES ($1, $2, 1, $3::jsonb, '{"ui:order":["name","medical"]}'::jsonb, now())`, ver, tpl, schema)
	r1, r2, r3 := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, due_at, status, created_at, late_policy, show_respondent, respondent_scope)
VALUES ($1, $2, '誓約書', $3, true, now() + interval '3 days', 'published', now(), 'reject', true, 'participation')`, r1, fyNow, ver)
	exec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, due_at, status, created_at, late_policy, show_respondent, respondent_scope)
VALUES ($1, $2, 'アンケート', $3, false, NULL, 'published', now(), 'reject', true, 'member')`, r2, fyNow, ver)
	exec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, due_at, status, created_at, late_policy, show_respondent, respondent_scope)
VALUES ($1, $2, '未公開の書類', $3, false, now() + interval '1 day', 'draft', now(), 'reject', true, 'participation')`, r3, fyNow, ver)

	// 提出: S1（P1・誓約書）、S2（P1・アンケート。回答者ごと: 代表・構成員一・構成員二）、S3（P1・未公開）
	s1, s2rep, s2m1, s2r2, s3 := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	sub := func(id, req uuid.UUID, respondentEmail string) {
		exec(`INSERT INTO submission (id, participation_id, requirement_id, respondent_person_id, status, reason, current_stage, late, draft, draft_file_ids, version, updated_at, reviewer_draft)
VALUES ($1, $2, $3, (SELECT id FROM person WHERE lower(email) = lower($4)), 'draft', '', 0, false, '{}'::jsonb, '[]'::jsonb, 1, now(), '{}'::jsonb)`, id, p1, req, respondentEmail)
	}
	sub(s1, r1, "")
	sub(s2rep, r2, "rep@example.test")
	sub(s2m1, r2, "member1@example.test")
	sub(s2r2, r2, "respondent2@example.test")
	sub(s3, r3, "")
	// 「ほかの回答者」の口（respondent2 の提出は構成員二だけが読める）も、代表の下書きは代表だけ

	// 人の口（ログインの Cookie）。行のない人は、セッションを直接作る
	login := func(email string) *client {
		c := newClient(t, ts)
		c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": email})
		return c
	}
	rep, lead, member1, respondent2 := login("rep@example.test"), login("lead@example.test"), login("member1@example.test"), login("respondent2@example.test")
	owner, teacher, officer, outsider, other := login("owner@example.test"), login("teacher@example.test"), login("officer@example.test"), login("outsider@example.test"), login("other@example.test")
	admin := login("admin@example.test")
	legacy := newClient(t, ts)
	setCookie(t, legacy, ts.URL, "hr_session", sessionFor(t, pool, legacyless.String(), "hr"))
	anon := newClient(t, ts)

	// ---- 自分の参加（GET /me/participations）----
	mine := func(c *client) []map[string]any {
		t.Helper()
		r := wsCall(t, c, "GET", "/api/v1/me/participations", nil, nil)
		if r.status != 200 {
			t.Fatalf("自分の参加: %d %s", r.status, r.body)
		}
		return wsRows(t, r)
	}
	if rows := mine(rep); len(rows) != 2 || rows[0]["id"] != p1.String() || rows[1]["id"] != p2.String() {
		t.Fatalf("代表の参加（今の年度が先。他団体の P3 は出さない）: %v", rows)
	} else if ms := rows[0]["memberships"].([]any); len(ms) != 2 || rows[0]["isCurrent"] != true || rows[0]["advisor"] != false {
		t.Fatalf("一参加一行・所属の畳み: %v", rows[0])
	}
	if rows := mine(teacher); len(rows) != 1 || rows[0]["advisor"] != true || len(rows[0]["memberships"].([]any)) != 0 {
		t.Fatalf("担当教員の参加: %v", rows)
	}
	if rows := mine(outsider); len(rows) != 0 {
		t.Fatalf("関係のない人に参加が見えた: %v", rows)
	}
	if rows := mine(legacy); len(rows) != 1 || rows[0]["id"] != p2.String() {
		t.Fatalf("旧 users の行がない人の参加: %v", rows)
	}
	if r := wsCall(t, anon, "GET", "/api/v1/me/participations", nil, nil); r.status != 401 {
		t.Fatalf("未ログイン: %d", r.status)
	}

	// ---- 名簿（GET /participations/{id}/members）。一般の構成員・回答者・ほかの人には出さない ----
	members := func(c *client, part uuid.UUID) wsReply {
		t.Helper()
		return wsCall(t, c, "GET", "/api/v1/participations/"+part.String()+"/members", nil, nil)
	}
	for name, c := range map[string]*client{"代表": rep, "二人目の代表": lead, "所管の職員": owner, "担当教員": teacher, "学生主事": officer, "管理者": admin} {
		r := members(c, p1)
		if r.status != 200 {
			t.Fatalf("%s が名簿を読めない: %d %s", name, r.status, r.body)
		}
		if rows := wsRows(t, r); len(rows) != 5 {
			t.Fatalf("%s の名簿の行数（一人の二役は二行）: %d", name, len(rows))
		}
	}
	if rows := wsRows(t, members(rep, p1)); rows[0]["email"] == nil || rows[0]["membershipId"] == nil {
		t.Fatalf("名簿の項目: %v", rows[0])
	}
	for name, c := range map[string]*client{"一般の構成員": member1, "回答者（一般の構成員）": respondent2, "関係のない人": outsider, "別の団体の代表": other} {
		r := members(c, p1)
		if r.status != 403 || strings.Contains(string(r.body), "@example.test") {
			t.Fatalf("%s に名簿が出た（%d）: %s", name, r.status, r.body)
		}
	}
	if r := members(other, p3); r.status != 200 || len(wsRows(t, r)) != 1 {
		t.Fatalf("P3 の代表は P3 の名簿を読める（行は一つ）: %d %s", r.status, r.body)
	}
	if r := members(rep, p3); r.status != 403 || strings.Contains(string(r.body), "other@example.test") {
		t.Fatalf("別の団体の代表は、ほかの団体の参加の名簿を読めない: %d %s", r.status, r.body)
	}
	if r := wsCall(t, anon, "GET", "/api/v1/participations/"+p1.String()+"/members", nil, nil); r.status != 401 {
		t.Fatalf("未ログインの名簿: %d", r.status)
	}

	// ---- 書類の一覧（GET /participations/{id}/submission-summaries）----
	summaries := func(c *client) wsReply {
		t.Helper()
		return wsCall(t, c, "GET", "/api/v1/participations/"+p1.String()+"/submission-summaries", nil, nil)
	}
	// 代表は、参加の書類（S1）と自分の回答（S2rep）だけ。ほかの回答者の回答と、未公開の要件は出さない
	if r := summaries(rep); r.status != 200 {
		t.Fatalf("代表の書類: %d %s", r.status, r.body)
	} else if rows := wsRows(t, r); len(rows) != 2 || !wsIDs(rows)[s1.String()] || !wsIDs(rows)[s2rep.String()] {
		t.Fatalf("代表に見える書類: %v", rows)
	} else if rows[0]["id"] != s1.String() || rows[0]["canEdit"] != true {
		t.Fatalf("締切の早い順・canEdit（代表は書ける）: %v", rows[0])
	}
	if r := summaries(member1); r.status != 200 {
		t.Fatalf("構成員一の書類: %d", r.status)
	} else if rows := wsRows(t, r); len(rows) != 2 || !wsIDs(rows)[s1.String()] || !wsIDs(rows)[s2m1.String()] || wsIDs(rows)[s2rep.String()] || wsIDs(rows)[s2r2.String()] {
		t.Fatalf("構成員一に見える書類（ほかの回答者のアンケートは出さない）: %v", rows)
	} else {
		for _, row := range rows {
			if row["id"] == s1.String() && row["canEdit"] != false {
				t.Fatalf("一般の構成員は誓約書を書けない: %v", row)
			}
		}
	}
	if r := summaries(respondent2); r.status != 200 {
		t.Fatalf("回答者二の書類: %d", r.status)
	} else if rows := wsIDs(wsRows(t, r)); !rows[s2r2.String()] || rows[s2rep.String()] || rows[s2m1.String()] {
		t.Fatalf("回答者二に見える書類: %v", rows)
	}
	if r := summaries(admin); r.status != 200 {
		t.Fatalf("管理者の書類: %d", r.status)
	} else if rows := wsIDs(wsRows(t, r)); !rows[s2rep.String()] || !rows[s2m1.String()] || !rows[s2r2.String()] || rows[s3.String()] {
		t.Fatalf("管理者は全員の回答を見られ、未公開の要件は出さない: %v", rows)
	}
	if r := summaries(teacher); r.status != 200 || len(wsRows(t, r)) != 0 {
		t.Fatalf("担当教員（構成員でない）は提出を読めない: %d %s", r.status, r.body)
	}
	if r := summaries(outsider); r.status != 404 {
		t.Fatalf("関係のない人の参加の書類は 404: %d", r.status)
	}
	if r := summaries(other); r.status != 404 {
		t.Fatalf("別の団体の代表は P1 の書類を見られない（404）: %d", r.status)
	}

	// ---- 提出の様式（GET /submissions/{id}/form）----
	form := func(c *client, id uuid.UUID) wsReply {
		t.Helper()
		return wsCall(t, c, "GET", "/api/v1/submissions/"+id.String()+"/form", nil, nil)
	}
	if r := form(rep, s2m1); r.status != 404 {
		t.Fatalf("代表は構成員一のアンケートを読めない（404）: %d %s", r.status, r.body)
	}
	if r := form(member1, s2rep); r.status != 404 {
		t.Fatalf("構成員一は代表のアンケートを読めない（404）: %d", r.status)
	}
	if r := form(respondent2, s2rep); r.status != 404 {
		t.Fatalf("回答者二は代表のアンケートを読めない（404）: %d", r.status)
	}
	if r := form(respondent2, s2r2); r.status != 200 {
		t.Fatalf("回答者は自分のアンケートを読める: %d %s", r.status, r.body)
	}
	if r := form(rep, s3); r.status != 404 {
		t.Fatalf("未公開の要件の提出は 404: %d", r.status)
	}
	if r := form(outsider, s1); r.status != 404 {
		t.Fatalf("関係のない人は様式を読めない（404）: %d", r.status)
	}
	if r := form(anon, s1); r.status != 401 {
		t.Fatalf("未ログインの様式: %d", r.status)
	}
	var f map[string]any
	if r := form(member1, s1); r.status != 200 {
		t.Fatalf("構成員一は誓約書の様式を読める: %d %s", r.status, r.body)
	} else if err := json.Unmarshal(r.body, &f); err != nil {
		t.Fatal(err)
	} else if f["canEdit"] != false || f["name"] != "誓約書" || f["schema"].(map[string]any)["type"] != "object" || f["uiSchema"] == nil {
		t.Fatalf("様式の形: %v", f)
	}

	// ---- 様式に残る x-sensitive は、ふつうの項目として保存・表示される（要配慮の仕組みは廃止）----
	const secret = "持病ABC"
	put := func(c *client, id uuid.UUID, ifMatch string, body any) wsReply {
		t.Helper()
		return wsCall(t, c, "PUT", "/api/v1/submissions/"+id.String()+"/draft", map[string]string{"If-Match": `"` + ifMatch + `"`}, body)
	}
	if r := put(rep, s1, "1", map[string]any{"data": map[string]any{"name": "山田", "members": []any{map[string]any{"name": "佐藤"}}, "medical": secret}, "fileIds": []any{}}); r.status != 200 {
		t.Fatalf("下書きの保存: %d %s", r.status, r.body)
	}
	if r := form(rep, s1); r.status != 200 || strings.Contains(string(r.body), "sensitiveFilled") {
		t.Fatalf("様式: %d %s", r.status, r.body)
	}
	if r := put(rep, s1, "2", map[string]any{"data": map[string]any{"name": "山田", "members": []any{map[string]any{"name": "佐藤"}}, "medical": nil}, "fileIds": []any{}}); r.status != 200 {
		t.Fatalf("項目を null で消す: %d %s", r.status, r.body)
	}

	// ---- 提出の 422: 足りない項目は一件ずつ、pointer は項目そのもの（例 /members/0/name）----
	if r := put(rep, s1, "3", map[string]any{"data": map[string]any{"members": []any{map[string]any{}}}, "fileIds": []any{}}); r.status != 200 {
		t.Fatalf("不完全な下書きは保存できる: %d %s", r.status, r.body)
	}
	submit := func(id uuid.UUID, ifMatch string) wsReply {
		t.Helper()
		return wsCall(t, rep, "POST", "/api/v1/submissions/"+id.String()+"/submit", map[string]string{"If-Match": `"` + ifMatch + `"`}, nil)
	}
	r := submit(s1, "4")
	if r.status != 422 {
		t.Fatalf("足りない項目の提出: %d %s", r.status, r.body)
	}
	var prob struct {
		Fields []struct{ Pointer, Keyword string } `json:"fields"`
	}
	if err := json.Unmarshal(r.body, &prob); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"/name|required": false, "/members/0/name|required": false}
	for _, f := range prob.Fields {
		if _, ok := want[f.Pointer+"|"+f.Keyword]; ok {
			want[f.Pointer+"|"+f.Keyword] = true
		}
	}
	for k, ok := range want {
		if !ok {
			t.Fatalf("fields に %s がない: %s", k, r.body)
		}
	}
	if len(prob.Fields) != 2 {
		t.Fatalf("fields は足りない項目ごとに一件（2件のはず）: %s", r.body)
	}

	// 直して提出できる（null で消した要配慮の項目が、提出の検証を壊さない）
	if r := put(rep, s1, "4", map[string]any{"data": map[string]any{"name": "山田", "members": []any{map[string]any{"name": "佐藤"}}}, "fileIds": []any{}}); r.status != 200 {
		t.Fatalf("直した下書き: %d %s", r.status, r.body)
	}
	if r := submit(s1, "5"); r.status != 200 {
		t.Fatalf("提出: %d %s", r.status, r.body)
	}
}
