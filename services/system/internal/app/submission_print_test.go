package app_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// 提出の PDF（13-FR-27・28）: 版面どおりの HTML を変換に渡す。読める人だけ。ほかの人の書類は出ない。提出したときの様式で出す。
func TestPrintSubmissionHTTP(t *testing.T) {
	var sent string // 変換に渡った HTML
	conv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f, _, err := r.FormFile("files")
		if err != nil {
			http.Error(w, "no file", http.StatusBadRequest)
			return
		}
		b, _ := io.ReadAll(f)
		sent = string(b)
		_, _ = w.Write([]byte("%PDF-1.7 converted"))
	}))
	t.Cleanup(conv.Close)
	ts, exec, _ := goAuthServerEnv(t, false, map[string]string{"GOTENBERG_URL": conv.URL})

	for _, u := range [][2]string{{"rep@example.test", "代表"}, {"teacher@example.test", "担当教員"}, {"outsider@example.test", "ほかの人"}} {
		exec(`INSERT INTO users (email, name, activated_at) VALUES ($1, $2, now() - interval '1 hour')`, u[0], u[1])
	}
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)
	fy, org, part, tpl, ver, req, sub := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 61, '今年度', true)`, fy)
	exec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体A/B', 'club')`, org)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', '店A')`, part, org, fy)
	exec(`INSERT INTO membership (id, participation_id, person_id, role) SELECT gen_random_uuid(), $1, id, 'representative' FROM person WHERE email = 'rep@example.test'`, part)
	exec(`INSERT INTO participation_advisor (participation_id, person_id, fiscal_year_id) SELECT $1, id, $2 FROM person WHERE email = 'teacher@example.test'`, part, fy)
	exec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, '届', now())`, tpl)
	exec(`INSERT INTO form_version (id, template_id, number, schema, ui_schema) VALUES ($1, $2, 1, '{}'::jsonb, '{}'::jsonb)`, ver, tpl)

	login := func(email string) *client {
		c := newClient(t, ts)
		c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": email})
		return c
	}
	admin, rep, teacher, outsider := login("admin@example.test"), login("rep@example.test"), login("teacher@example.test"), login("outsider@example.test")

	// 版面の書き間違いは、保存のときに分かる
	schema := map[string]any{"type": "object", "properties": map[string]any{
		"name":    map[string]any{"type": "string", "title": "品名"},
		"photo":   map[string]any{"type": "string", "title": "写真", "format": "file-ref"},
		"medical": map[string]any{"type": "string", "title": "持病", "x-sensitive": true},
		"pledge":  map[string]any{"type": "boolean", "title": "宣誓", "x-editableBy": "reviewer"},
	}}
	layout := func(typ string) map[string]any {
		return map[string]any{"title": "販売願", "blocks": []any{
			map[string]any{"type": typ, "rows": []any{[]any{map[string]any{"text": "品名は{name}・{medical}"}}}},
			map[string]any{"type": "images", "field": "photo"},
			map[string]any{"type": "pledges", "items": []any{map[string]any{"field": "pledge", "text": "指導します"}}},
			map[string]any{"type": "reviews", "min": 2, "approval": "許可", "columns": []any{map[string]any{"label": "教員", "roles": []string{"supervising_teacher"}}}},
		}}
	}
	save := func(typ string) wsReply {
		return wsCall(t, admin, "PUT", "/api/v1/form-versions/"+ver.String(), nil, map[string]any{"schema": schema, "uiSchema": map[string]any{"ui:print": layout(typ)}})
	}
	if r := save("tabel"); r.status != 400 || !strings.Contains(string(r.body), "invalid-print-layout") || !strings.Contains(string(r.body), "block 1") {
		t.Fatalf("版面の書き間違い: %d %s", r.status, r.body)
	}
	if r := save("table"); r.status >= 300 {
		t.Fatalf("版面の保存: %d %s", r.status, r.body)
	}
	exec(`UPDATE form_version SET published_at = now() WHERE id = $1`, ver)
	exec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, status, created_at, late_policy, show_respondent, respondent_scope)
VALUES ($1, $2, '販売届', $3, true, 'published', now(), 'reject', true, 'participation')`, req, fy, ver)
	exec(`INSERT INTO review_stage (requirement_id, position, role, pass_rule, deadline_business_days) VALUES ($1, 1, 'supervising_teacher', 'one', 3)`, req)
	exec(`INSERT INTO submission (id, participation_id, requirement_id, status, reason, current_stage, late, draft, draft_file_ids, version, updated_at, reviewer_draft)
VALUES ($1, $2, $3, 'draft', '', 0, false, '{}'::jsonb, '[]'::jsonb, 1, now(), '{}'::jsonb)`, sub, part, req)

	base := "/api/v1/submissions/" + sub.String()
	pdf := func(c *client) wsReply { t.Helper(); return wsCall(t, c, "GET", base+"/pdf", nil, nil) }
	if r := pdf(rep); r.status != 409 {
		t.Fatalf("提出の前は 409: %d %s", r.status, r.body)
	}

	// 画像を付けて提出する
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewGray(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	up := wsCall(t, rep, "POST", "/api/v1/files", nil, map[string]any{"name": "表示.png", "contentBase64": img.Bytes()})
	var file struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(up.body, &file); err != nil || file.ID == "" {
		t.Fatalf("添付: %d %s", up.status, up.body)
	}
	version := func(r wsReply) map[string]string {
		t.Helper()
		var s struct {
			Version json.Number `json:"version"`
		}
		if err := json.Unmarshal(r.body, &s); err != nil || r.status != 200 {
			t.Fatalf("%d %s", r.status, r.body)
		}
		return map[string]string{"If-Match": `"` + s.Version.String() + `"`}
	}
	v := version(wsCall(t, rep, "PUT", base+"/draft", map[string]string{"If-Match": `"1"`},
		map[string]any{"data": map[string]any{"name": "<i>たこ焼き</i>", "photo": file.ID, "medical": "持病ABC"}, "fileIds": []string{file.ID}}))
	v = version(wsCall(t, rep, "POST", base+"/submit", v, nil))

	r := pdf(rep)
	if r.status != 200 || string(r.body) != "%PDF-1.7 converted" || r.hdr.Get("Content-Type") != "application/pdf" || r.hdr.Get("Cache-Control") != "private, no-store" {
		t.Fatalf("代表の PDF: %d %v %s", r.status, r.hdr, r.body)
	}
	// 名前の / は全角にする（2026年度_販売届_団体A／B_第1版.pdf）
	if cd := r.hdr.Get("Content-Disposition"); !strings.Contains(cd, "%EF%BC%8F") || !strings.HasPrefix(cd, "attachment") {
		t.Errorf("ファイル名: %s", cd)
	}
	if !strings.Contains(sent, "品名は&lt;i&gt;たこ焼き&lt;/i&gt;") || !strings.Contains(sent, `src="data:image/png;base64,`) || !strings.Contains(sent, "持病ABC") {
		t.Errorf("変換に渡した HTML: %s", sent)
	}
	if strings.Contains(sent, `aria-label="選択"`) {
		t.Error("教員の宣誓は、まだ付かない")
	}

	// 担当教員が宣誓に印を付けて承認すると、団体の PDF にも出る。画像は審査の担当にも出る
	v = version(wsCall(t, teacher, "POST", base+"/review", v, nil))
	v = version(wsCall(t, teacher, "PUT", base+"/reviewer-data", v, map[string]any{"data": map[string]any{"pledge": true}}))
	version(wsCall(t, teacher, "POST", base+"/reviews", v, map[string]any{"decision": "approve"}))
	for name, c := range map[string]*client{"代表": rep, "担当教員": teacher, "管理者": admin} {
		sent = ""
		if r := pdf(c); r.status != 200 {
			t.Fatalf("%s: %d %s", name, r.status, r.body)
		}
		if !strings.Contains(sent, `aria-label="選択"`) || !strings.Contains(sent, "data:image/png") || !strings.Contains(sent, "承認\n20") {
			t.Errorf("%s の PDF に、宣誓・画像・許可がない: %s", name, sent[strings.Index(sent, "<body>"):])
		}
	}
	// 公開後に様式が変わっても、提出したときの様式で出す（11-FR-82）
	ver2 := uuid.New()
	exec(`INSERT INTO form_version (id, template_id, number, schema, ui_schema, published_at) VALUES ($1, $2, 2, '{"type":"object","properties":{"other":{"type":"string","title":"別の項目"}}}'::jsonb, '{}'::jsonb, now())`, ver2, tpl)
	exec(`UPDATE requirement SET form_version_id = $1 WHERE id = $2`, ver2, req)
	sent = ""
	if r := pdf(rep); r.status != 200 || !strings.Contains(sent, "販売願") || !strings.Contains(sent, "たこ焼き") {
		t.Errorf("公開後に変えたあとの PDF: %d %s", r.status, sent)
	}
	sent = ""
	if r := pdf(outsider); r.status != 404 || sent != "" {
		t.Errorf("関係のない人: %d", r.status)
	}
	if r := pdf(newClient(t, ts)); r.status != 401 {
		t.Errorf("未ログイン: %d", r.status)
	}
}
