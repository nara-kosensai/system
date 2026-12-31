package app_test

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// 様式の雛形（11-FR-06）: 管理者が付けた雛形は、その様式の提出を読める参加の人だけが受け取れる。
// 定義に書かれていないファイルは、読める人にも配らない。
func TestFormTemplateDownload(t *testing.T) {
	ts, exec := goAuthServer(t)
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('member@example.test', '代表', now() - interval '1 hour')`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('outsider@example.test', '外の人', now() - interval '1 hour')`)
	admin := newClient(t, ts)
	admin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "admin@example.test"})

	// 雛形のファイル（PDF として検査を通す）
	blank := []byte("%PDF-1.4 blank form")
	res, up := admin.do("POST", "/api/v1/files", map[string]any{"name": "誓約書.pdf", "contentBase64": base64.StdEncoding.EncodeToString(blank)})
	if res.StatusCode != 201 || up["status"] != "clean" {
		t.Fatalf("雛形のアップロード: %d %v", res.StatusCode, up)
	}
	fileID := up["id"].(string)
	// 定義に書かれていない別のファイル
	res, other := admin.do("POST", "/api/v1/files", map[string]any{"name": "別.pdf", "contentBase64": base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 other"))})
	if res.StatusCode != 201 {
		t.Fatalf("別のアップロード: %d %v", res.StatusCode, other)
	}
	otherID := other["id"].(string)

	schema := func(fid string) map[string]any {
		return map[string]any{"type": "object", "properties": map[string]any{"form": map[string]any{"type": "object",
			"properties": map[string]any{"blank": map[string]any{"type": "string", "format": "file-ref", "templateFileId": fid}}}}}
	}
	// 雛形を付けた様式を作って公開する
	res, tpl := admin.do("POST", "/api/v1/form-templates", map[string]any{"name": "誓約書", "schema": schema(fileID)})
	if res.StatusCode != 201 {
		t.Fatalf("様式の作成: %d %v", res.StatusCode, tpl)
	}
	tplID, verID := tpl["id"].(string), tpl["versionId"].(string)
	if res, _ := admin.do("POST", "/api/v1/form-versions/"+verID+"/publish", nil); res.StatusCode != 204 {
		t.Fatalf("公開: %d", res.StatusCode)
	}

	// 年度・団体・参加・要件・提出を、データベースに直接置く（代表の人が、この様式の提出を読める）
	fy, org, part, req, sub := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	member1 := newClient(t, ts)
	member1.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "member@example.test"})
	_, me := member1.do("GET", "/api/v1/me", nil)
	member := uuid.MustParse(fmt.Sprint(me["id"]))
	exec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 987, 'テスト年度')`, fy)
	exec(`INSERT INTO organization (id, name, kind) VALUES ($1, 'テスト団体', 'club')`, org)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', '模擬店')`, part, org, fy)
	exec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'representative')`, uuid.New(), part, member)
	exec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, due_at, status, created_at)
VALUES ($1, $2, '誓約', $3, true, now() + interval '1 day', 'published', now())`, req, fy, verID)
	exec(`INSERT INTO submission (id, participation_id, requirement_id, status, reason, current_stage, late, draft, draft_file_ids, version, updated_at, reviewer_draft)
VALUES ($1, $2, $3, 'draft', '', 0, false, '{}'::jsonb, '[]'::jsonb, 1, now(), '{}'::jsonb)`, sub, part, req)

	url := func(fid string) string { return ts.URL + "/api/v1/form-versions/" + verID + "/templates/" + fid }
	get := func(c *client, u string) (*http.Response, []byte) {
		t.Helper()
		req, _ := http.NewRequest("GET", u, nil)
		res, err := c.c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, b
	}

	// 代表の人は、参照されている雛形を受け取れる（中身と attachment の応答ヘッダー）
	res, body := get(member1, url(fileID))
	if res.StatusCode != 200 || string(body) != string(blank) {
		t.Fatalf("参加の人が雛形を受け取れない: %d %q", res.StatusCode, body)
	}
	if cd := res.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment;") || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("応答ヘッダー: %q", cd)
	}
	// 定義に書かれていないファイルは、読める人にも 404
	if res, _ := get(member1, url(otherID)); res.StatusCode != 404 {
		t.Fatalf("定義に書かれていないファイル: %d", res.StatusCode)
	}
	if res, _ := get(member1, url(uuid.New().String())); res.StatusCode != 404 {
		t.Fatalf("存在しないファイル: %d", res.StatusCode)
	}
	// 提出を読めない人は受け取れない。ログインしていなければ 401
	outsider := newClient(t, ts)
	outsider.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "outsider@example.test"})
	if res, _ := get(outsider, url(fileID)); res.StatusCode != 404 {
		t.Fatalf("提出を読めない人: %d", res.StatusCode)
	}
	if res, _ := get(newClient(t, ts), url(fileID)); res.StatusCode != 401 {
		t.Fatalf("未ログイン: %d", res.StatusCode)
	}
	// 管理者は受け取れる
	if res, _ := get(admin, url(fileID)); res.StatusCode != 200 {
		t.Fatalf("管理者: %d", res.StatusCode)
	}

	// 下書きの保存: 知らない雛形・検査を通っていない雛形は 400（invalid-template-file）
	res, draft := admin.do("POST", "/api/v1/form-templates/"+tplID+"/versions", nil)
	if res.StatusCode != 201 {
		t.Fatalf("新しい版: %d %v", res.StatusCode, draft)
	}
	draftID := draft["id"].(string)
	res, p := admin.do("PUT", "/api/v1/form-versions/"+draftID, map[string]any{"schema": schema(uuid.New().String())})
	if res.StatusCode != 400 || !strings.HasSuffix(fmt.Sprint(p["type"]), "/invalid-template-file") {
		t.Fatalf("知らない雛形の保存: %d %v", res.StatusCode, p)
	}
	if res, _ := admin.do("PUT", "/api/v1/form-versions/"+draftID, map[string]any{"schema": schema(fileID)}); res.StatusCode != 204 {
		t.Fatalf("検査を通った雛形の保存: %d", res.StatusCode)
	}
}
