package app_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// doAny は JSON の配列も含めて応答を読む（client.do は対象の JSON がオブジェクトのときだけ）。
func doAny(t *testing.T, c *client, method, path string, body any) (*http.Response, any) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.ts.URL+path, rd)
	req.Header.Set("Content-Type", "application/json")
	if method != http.MethodGet {
		req.Header.Set("Origin", "http://localhost:3001")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	res, err := c.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var v any
	_ = json.Unmarshal(raw, &v)
	return res, v
}

// 管理の画面（SPEC-11 §7・11-FR-01・10・11・33）: 様式の一覧（型）、年度の要件の一覧・変更・段の入れ替え・公開後の拒否、担当の名前。
func TestDocumentAdminScreens(t *testing.T) {
	ts, exec := goAuthServer(t)
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)
	// 所管部門のスタッフは、今は審査の担当の表に行を足して使う（決まった担当は builtin だけ）
	exec(`INSERT INTO reviewer_role (key, name) VALUES ('department_staff', '所管部門のスタッフ') ON CONFLICT DO NOTHING`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('member@example.test', '代表', now() - interval '1 hour')`)
	admin := newClient(t, ts)
	admin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "admin@example.test"})
	member := newClient(t, ts)
	member.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "member@example.test"})
	_, me := member.do("GET", "/api/v1/me", nil)
	personID := fmt.Sprint(me["id"])

	fy := uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 986, 'テスト年度')`, fy)

	// 型 form: 入力フォーム型の様式。版を公開する
	res, form := admin.do("POST", "/api/v1/form-templates", map[string]any{"name": "販売届", "schema": map[string]any{"type": "object"}})
	if res.StatusCode != 201 {
		t.Fatalf("様式の作成: %d %v", res.StatusCode, form)
	}
	if res, _ := admin.do("POST", "/api/v1/form-versions/"+form["versionId"].(string)+"/publish", nil); res.StatusCode != 204 {
		t.Fatalf("公開: %d", res.StatusCode)
	}

	// 型 file: 雛形のファイルを付けた様式
	res, up := admin.do("POST", "/api/v1/files", map[string]any{"name": "誓約書.pdf", "contentBase64": base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 blank"))})
	if res.StatusCode != 201 || up["status"] != "clean" {
		t.Fatalf("雛形: %d %v", res.StatusCode, up)
	}
	fileSchema := map[string]any{"type": "object", "properties": map[string]any{"blank": map[string]any{"type": "string", "format": "file-ref", "templateFileId": up["id"]}}}
	res, file := admin.do("POST", "/api/v1/form-templates", map[string]any{"name": "誓約書", "kind": "file", "schema": fileSchema})
	if res.StatusCode != 201 {
		t.Fatalf("file 型の作成: %d %v", res.StatusCode, file)
	}
	admin.do("POST", "/api/v1/form-versions/"+file["versionId"].(string)+"/publish", nil)

	// 様式の一覧（作った順。型と版）
	res, list := doAny(t, admin, "GET", "/api/v1/form-templates", nil)
	if res.StatusCode != 200 {
		t.Fatalf("様式の一覧: %d %v", res.StatusCode, list)
	}
	types := map[string]string{}
	for _, it := range list.([]any) {
		m := it.(map[string]any)
		types[m["name"].(string)] = m["type"].(string)
		if vs := m["versions"].([]any); len(vs) != 1 || vs[0].(map[string]any)["published"] != true {
			t.Fatalf("版: %v", m["versions"])
		}
	}
	if types["販売届"] != "form" || types["誓約書"] != "file" {
		t.Fatalf("型: %v", types)
	}

	// 要件を作る。公開した版だけ使える
	formVer := form["versionId"].(string)
	body := map[string]any{"name": "販売届", "formVersionId": formVer, "required": true, "dueAt": "2026-12-01T00:00:00Z"}
	res, created := admin.do("POST", "/api/v1/fiscal-years/"+fy.String()+"/requirements", body)
	if res.StatusCode != 201 {
		t.Fatalf("要件の作成: %d %v", res.StatusCode, created)
	}
	reqID := created["id"].(string)

	// 年度の一覧に、様式の名前と版の番号つきで出る
	res, reqs := doAny(t, admin, "GET", "/api/v1/fiscal-years/"+fy.String()+"/requirements", nil)
	if res.StatusCode != 200 || len(reqs.([]any)) != 1 {
		t.Fatalf("要件の一覧: %d %v", res.StatusCode, reqs)
	}
	first := reqs.([]any)[0].(map[string]any)
	if first["formName"] != "販売届" || first["formVersionNumber"] != float64(1) || first["status"] != "draft" {
		t.Fatalf("一覧の中身: %v", first)
	}

	// 下書きの属性を変える（名前・締切後の扱い）
	body["name"] = "販売届（改）"
	body["latePolicy"] = "accept_late"
	if res, v := admin.do("PUT", "/api/v1/requirements/"+reqID, body); res.StatusCode != 204 {
		t.Fatalf("要件の更新: %d %v", res.StatusCode, v)
	}
	if res, got := admin.do("GET", "/api/v1/requirements/"+reqID, nil); got["name"] != "販売届（改）" || got["latePolicy"] != "accept_late" || got["formName"] != "販売届" {
		t.Fatalf("更新の読み直し: %d %v", res.StatusCode, got)
	}

	// 審査プロセス: 存在しない担当は拒む（何も変えない）。担当教員も1営業日から。正しければ全部置き換える
	stages := func(list ...map[string]any) map[string]any {
		items := make([]any, 0, len(list))
		for _, s := range list {
			items = append(items, s)
		}
		return map[string]any{"stages": items}
	}
	if res, p := admin.do("PUT", "/api/v1/requirements/"+reqID+"/stages", stages(
		map[string]any{"role": "department_staff", "passRule": "one", "deadlineBusinessDays": 3},
		map[string]any{"role": "no-such-role", "passRule": "all", "deadlineBusinessDays": 2},
	)); res.StatusCode != 400 || !strings.HasSuffix(fmt.Sprint(p["type"]), "/invalid-stage") {
		t.Fatalf("存在しない担当: %d %v", res.StatusCode, p)
	}
	if res, v := admin.do("PUT", "/api/v1/requirements/"+reqID+"/stages", stages(
		map[string]any{"role": "department_staff", "passRule": "one", "deadlineBusinessDays": 3},
		map[string]any{"role": "supervising_teacher", "passRule": "all", "deadlineBusinessDays": 1},
	)); res.StatusCode != 204 {
		t.Fatalf("段の置き換え: %d %v", res.StatusCode, v)
	}
	if _, v := doAny(t, admin, "GET", "/api/v1/requirements/"+reqID+"/stages", nil); len(v.([]any)) != 2 {
		t.Fatalf("段の数: %v", v)
	}

	// 担当（役割表）: 人の名前つきで読める
	if res, v := admin.do("PUT", "/api/v1/fiscal-years/"+fy.String()+"/role-assignments/department_staff", map[string]any{"personIds": []string{personID}}); res.StatusCode != 204 {
		t.Fatalf("担当の登録: %d %v", res.StatusCode, v)
	}
	res, roles := admin.do("GET", "/api/v1/fiscal-years/"+fy.String()+"/role-assignments/department_staff/list", nil)
	people, _ := roles["people"].([]any)
	if res.StatusCode != 200 || len(people) != 1 || people[0].(map[string]any)["displayName"] != "代表" {
		t.Fatalf("担当の名前: %d %v", res.StatusCode, roles)
	}

	// 公開すると、もう変えられない（409）
	if res, v := admin.do("POST", "/api/v1/requirements/"+reqID+"/publish", nil); res.StatusCode != 204 {
		t.Fatalf("公開: %d %v", res.StatusCode, v)
	}
	if res, p := admin.do("PUT", "/api/v1/requirements/"+reqID, body); res.StatusCode != 409 || !strings.HasSuffix(fmt.Sprint(p["type"]), "/requirement-published") {
		t.Fatalf("公開後の更新: %d %v", res.StatusCode, p)
	}
	if res, p := admin.do("PUT", "/api/v1/requirements/"+reqID+"/stages", stages()); res.StatusCode != 409 {
		t.Fatalf("公開後の段: %d %v", res.StatusCode, p)
	}

	// 団体・参加の人は、この一覧（管理者の画面）を読めない
	if res, _ := doAny(t, member, "GET", "/api/v1/fiscal-years/"+fy.String()+"/requirements", nil); res.StatusCode != 403 {
		t.Fatalf("参加の人が要件の一覧を読めた: %d", res.StatusCode)
	}
}
