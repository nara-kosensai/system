package app_test

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
)

// 提出前の確認（11-FR-81）と公開後の編集（11-FR-82）を、HTTP で最初から最後まで通す。
// 行レベルセキュリティ（DB_APP_ROLE）を効かせ、受信箱の購読者も動かす。

type reviseWorld struct {
	t                          *testing.T
	admin, rep, teacher, other *client
	fy                         uuid.UUID
	p1, p2, p3                 uuid.UUID
	deliver                    func()
	query                      func(sql string, args ...any) string
}

func newReviseWorld(t *testing.T) *reviseWorld {
	t.Helper()
	srv, pool := goAuthServerSrv(t, false, map[string]string{"DB_APP_ROLE": "hr_app"})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	w := &reviseWorld{t: t, fy: uuid.New(), p1: uuid.New(), p2: uuid.New(), p3: uuid.New()}
	// 本番の配信と同じく、システムの仕事として配る
	w.deliver = func() {
		t.Helper()
		if _, err := srv.Dispatcher.DispatchBatch(tx.WithSystem(t.Context()), 100); err != nil {
			t.Fatal(err)
		}
	}
	w.query = func(sql string, args ...any) string {
		t.Helper()
		var out string
		if err := pool.QueryRow(t.Context(), sql, args...).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)
	for _, n := range []string{"rep", "teacher", "other"} {
		exec(`INSERT INTO users (email, name, activated_at) VALUES ($1, $2, now() - interval '1 hour')`, n+"@example.test", n)
	}
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9301, '今年度', true)`, w.fy)
	for i, p := range []uuid.UUID{w.p1, w.p2, w.p3} {
		org := uuid.New()
		exec(`INSERT INTO organization (id, name, kind) VALUES ($1, $2, 'club')`, org, fmt.Sprintf("テスト団体%d", i+1))
		exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, $4, $5)`,
			p, org, w.fy, []string{"shop", "shop", "stage"}[i], fmt.Sprintf("参加%d", i+1))
	}
	exec(`INSERT INTO membership (id, participation_id, person_id, role) SELECT gen_random_uuid(), $1, id, 'representative' FROM person WHERE email = 'rep@example.test'`, w.p1)
	exec(`INSERT INTO membership (id, participation_id, person_id, role) SELECT gen_random_uuid(), $1, id, 'representative' FROM person WHERE email = 'other@example.test'`, w.p2)
	exec(`INSERT INTO participation_advisor (participation_id, person_id, fiscal_year_id) SELECT $1, id, $2 FROM person WHERE email = 'teacher@example.test'`, w.p1, w.fy)
	login := func(name string) *client {
		c := newClient(t, ts)
		c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": name + "@example.test"})
		return c
	}
	w.admin, w.rep, w.teacher, w.other = login("admin"), login("rep"), login("teacher"), login("other")
	return w
}

// call は要求を送り、期待の状態を確かめて、応答の本文を返す。
func (w *reviseWorld) call(c *client, want int, method, path string, version int, body any) map[string]any {
	w.t.Helper()
	hdr := map[string]string{}
	if version > 0 {
		hdr["If-Match"] = fmt.Sprintf("%q", fmt.Sprint(version))
	}
	r := wsCall(w.t, c, method, "/api/v1"+path, hdr, body)
	if r.status != want {
		w.t.Fatalf("%s %s: %d（期待 %d） %s", method, path, r.status, want, r.body)
	}
	out := map[string]any{}
	_ = json.Unmarshal(r.body, &out)
	return out
}

func (w *reviseWorld) publish(name string, schema map[string]any, extra map[string]any, stages []any) (req, version string) {
	w.t.Helper()
	f := w.call(w.admin, 201, "POST", "/form-templates", 0, map[string]any{"name": name, "schema": schema})
	version = f["versionId"].(string)
	req = w.call(w.admin, 201, "POST", "/fiscal-years/"+w.fy.String()+"/requirements", 0, w.settings(name, version, extra))["id"].(string)
	if stages != nil {
		w.call(w.admin, 204, "PUT", "/requirements/"+req+"/stages", 0, map[string]any{"stages": stages})
	}
	w.call(w.admin, 204, "POST", "/requirements/"+req+"/publish", 0, nil)
	return req, version
}

func (w *reviseWorld) settings(name, version string, extra map[string]any) map[string]any {
	b := map[string]any{"name": name, "formVersionId": version, "targetKinds": []string{"shop"}, "submitterRoles": []string{"representative"}}
	for k, v := range extra {
		b[k] = v
	}
	return b
}

func (w *reviseWorld) submission(req string, p uuid.UUID) string {
	w.t.Helper()
	return w.query(`SELECT id::text FROM submission WHERE requirement_id = $1::uuid AND participation_id = $2`, req, p)
}

// inbox は溜まった配信を済ませてから、受信箱の見出しの数を確かめる。
func (w *reviseWorld) inbox(c *client, prefix string, want int) {
	w.t.Helper()
	w.deliver()
	r := wsCall(w.t, c, "GET", "/api/v1/inbox", nil, nil)
	n := 0
	for _, it := range wsRows(w.t, r) {
		if strings.HasPrefix(it["title"].(string), prefix) {
			n++
		}
	}
	if n != want {
		w.t.Fatalf("受信箱の「%s」が %d 件でない: %s", prefix, want, r.body)
	}
}

func obj(props map[string]any) map[string]any {
	return map[string]any{"type": "object", "properties": props}
}
func text(title string) map[string]any { return map[string]any{"type": "string", "title": title} }

func versionOf(m map[string]any) int { return int(m["version"].(float64)) }

func TestConfirmSubmitAndReviseHTTP(t *testing.T) {
	w := newReviseWorld(t)
	roles := map[string]any{"confirmRoles": []string{"representative", "supervising_teacher"}}
	req, v1 := w.publish("調理届", obj(map[string]any{"name": text("名前"), "memo": text("備考")}), roles, nil)
	s1, s2 := w.submission(req, w.p1), w.submission(req, w.p2)

	// ---- 確認: 全員が確認するまで提出できない ----
	d := w.call(w.rep, 200, "PUT", "/submissions/"+s1+"/draft", 1, map[string]any{"data": map[string]any{"name": "焼きそば", "memo": "火気"}})
	if got := w.call(w.rep, 200, "GET", "/submissions/"+s1, 0, nil); got["draftUpdatedByName"] != "rep" {
		t.Fatalf("最後に保存した人: %v", got)
	}
	if e := w.call(w.rep, 409, "POST", "/submissions/"+s1+"/submit", versionOf(d), nil); !strings.HasSuffix(e["type"].(string), "confirmation-required") {
		t.Fatalf("確認の前の提出: %v", e)
	}
	w.call(w.teacher, 403, "POST", "/submissions/"+s1+"/confirmation/start", versionOf(d), nil)
	d = w.call(w.rep, 200, "POST", "/submissions/"+s1+"/confirmation/start", versionOf(d), nil)
	w.inbox(w.teacher, "確認待ち: 調理届", 1)
	w.call(w.rep, 409, "PUT", "/submissions/"+s1+"/draft", versionOf(d), map[string]any{"data": map[string]any{"name": "別"}})
	w.call(w.other, 404, "GET", "/submissions/"+s1+"/confirmation", 0, nil)
	if f := w.call(w.teacher, 200, "GET", "/submissions/"+s1+"/form", 0, nil); f["canEdit"] != false {
		t.Fatalf("担当教員が書けてしまう: %v", f)
	}
	w.call(w.teacher, 200, "POST", "/submissions/"+s1+"/confirmation/confirm", versionOf(d), nil)
	w.inbox(w.teacher, "確認待ち: 調理届", 0)
	w.call(w.rep, 409, "POST", "/submissions/"+s1+"/submit", versionOf(d), nil)
	if c := w.call(w.rep, 200, "POST", "/submissions/"+s1+"/confirmation/confirm", versionOf(d), nil); c["complete"] != true {
		t.Fatalf("全員の確認: %v", c)
	}
	d = w.call(w.rep, 200, "POST", "/submissions/"+s1+"/submit", versionOf(d), nil)
	if d["status"] != "approved" || d["confirming"] != false {
		t.Fatalf("提出: %v", d)
	}

	// もう一つの団体は担当教員がいないので、確認を始められない
	o := w.call(w.other, 200, "PUT", "/submissions/"+s2+"/draft", 1, map[string]any{"data": map[string]any{"name": "B", "memo": "消える値"}})
	if e := w.call(w.other, 409, "POST", "/submissions/"+s2+"/confirmation/start", versionOf(o), nil); !strings.HasSuffix(e["type"].(string), "confirmer-missing") {
		t.Fatalf("対象者のいない確認: %v", e)
	}

	// ---- 公開後の編集 ----
	next := obj(map[string]any{"name": text("店名"), "q_new": text("新しい項目")})
	body := func(base string, schema map[string]any, extra map[string]any) map[string]any {
		b := map[string]any{"requirement": w.settings("調理届", base, roles), "baseFormVersionId": base, "schema": schema, "uiSchema": map[string]any{}, "notify": false}
		for k, v := range extra {
			b[k] = v
		}
		return b
	}
	path := "/requirements/" + req + "/revise"
	w.call(w.rep, 403, "POST", path, 0, body(v1, next, nil))
	dry := w.call(w.admin, 200, "POST", path, 0, body(v1, next, map[string]any{"dryRun": true}))
	removed := dry["removed"].([]any)[0].(map[string]any)
	if removed["key"] != "memo" || removed["answers"] != 1.0 || removed["drafts"] != 1.0 || dry["changedDrafts"] != 1.0 || dry["formVersionId"] != v1 {
		t.Fatalf("影響: %v", dry)
	}
	if got := w.call(w.admin, 200, "GET", "/requirements/"+req, 0, nil); got["formVersionId"] != v1 {
		t.Fatal("dryRun で要件が変わった")
	}
	w.call(w.admin, 422, "POST", path, 0, body(v1, obj(map[string]any{"name": map[string]any{"type": "number"}}), nil))
	w.call(w.admin, 400, "POST", path, 0, body(v1, map[string]any{"type": 5}, nil))
	locked := body(v1, next, nil)
	locked["requirement"] = w.settings("調理届", v1, map[string]any{"respondentScope": "member"})
	w.call(w.admin, 409, "POST", path, 0, locked)

	// 対象に展示を足し、知らせる
	wide := body(v1, next, map[string]any{"notify": true, "message": "項目を直しました"})
	wide["requirement"] = w.settings("調理届", v1, map[string]any{"confirmRoles": []string{"representative"}, "targetKinds": []string{"shop", "stage"}})
	v2 := w.call(w.admin, 200, "POST", path, 0, wide)["formVersionId"].(string)
	if v2 == v1 {
		t.Fatal("新しい版ができていない")
	}
	w.inbox(w.rep, "フォーム更新: 調理届", 1)
	w.inbox(w.other, "フォーム更新: 調理届", 1)
	w.call(w.admin, 409, "POST", path, 0, body(v1, next, nil)) // 古い画面からの更新
	if id := w.submission(req, w.p3); id == "" {
		t.Fatal("足した対象に提出ができていない")
	}
	cur := w.call(w.other, 200, "GET", "/submissions/"+s2, 0, nil)
	if data := cur["data"].(map[string]any); data["memo"] != nil || data["name"] != "B" || cur["formVersionId"] != v2 {
		t.Fatalf("下書きの変換: %v", cur)
	}
	w.call(w.other, 412, "PUT", "/submissions/"+s2+"/draft", versionOf(o), map[string]any{"data": map[string]any{"name": "B", "memo": "x"}})
	// 古い画面が、消した項目を今の版で送り返しても残さない
	cur = w.call(w.other, 200, "PUT", "/submissions/"+s2+"/draft", versionOf(cur), map[string]any{"data": map[string]any{"name": "B", "memo": "x", "q_new": "y"}})
	if data := cur["data"].(map[string]any); data["memo"] != nil || data["q_new"] != "y" {
		t.Fatalf("消した項目が戻った: %v", cur)
	}
	// 提出済みの改訂は変わらず、当時の様式で読める
	revs := wsRows(t, wsCall(t, w.rep, "GET", "/api/v1/submissions/"+s1+"/revisions", nil, nil))
	if revs[0]["data"].(map[string]any)["memo"] != "火気" || revs[0]["formVersionId"] != v1 {
		t.Fatalf("改訂が変わった: %v", revs)
	}
	if f := w.call(w.rep, 200, "GET", "/submissions/"+s1+"/form?revision=1", 0, nil); f["formVersionId"] != v1 {
		t.Fatalf("改訂の様式: %v", f)
	}

	// 並びだけの変更は、進行中の確認を止めず、下書きの版も上げない
	cur = w.call(w.other, 200, "POST", "/submissions/"+s2+"/confirmation/start", versionOf(cur), nil)
	order := body(v2, next, map[string]any{"uiSchema": map[string]any{"ui:order": []string{"q_new", "name"}}})
	order["requirement"] = wide["requirement"]
	v3 := w.call(w.admin, 200, "POST", path, 0, order)["formVersionId"].(string)
	if got := w.call(w.other, 200, "GET", "/submissions/"+s2, 0, nil); got["confirming"] != true || versionOf(got) != versionOf(cur) || got["formVersionId"] != v3 {
		t.Fatalf("並びの変更のあと: %v", got)
	}
	// 確認する役割をなくすと、確認中は解除され、また書ける
	none := body(v3, next, map[string]any{"uiSchema": order["uiSchema"]})
	none["requirement"] = w.settings("調理届", v3, map[string]any{"targetKinds": []string{"shop", "stage"}})
	if r := w.call(w.admin, 200, "POST", path, 0, none); r["formVersionId"] != v3 {
		t.Fatalf("設定だけの変更で版が増えた: %v", r)
	}
	cur = w.call(w.other, 200, "GET", "/submissions/"+s2, 0, nil)
	if cur["confirming"] != false {
		t.Fatalf("確認が解除されていない: %v", cur)
	}
	w.inbox(w.other, "確認待ち: 調理届", 0)
	w.call(w.other, 200, "POST", "/submissions/"+s2+"/submit", versionOf(cur), nil)
	// 昔の名前は、別の項目に使えない
	reuse := body(v3, obj(map[string]any{"name": text("店名"), "memo": text("別の項目")}), nil)
	reuse["requirement"] = none["requirement"]
	w.call(w.admin, 422, "POST", path, 0, reuse)
}

// 審査中の提出は、公開後の編集で変わらない。取り下げて編集できる状態に戻ると、今の様式に合わせる。
func TestReviseLeavesSubmittedUntilReopenedHTTP(t *testing.T) {
	w := newReviseWorld(t)
	req, v1 := w.publish("誓約書", obj(map[string]any{"name": text("名前"), "memo": text("備考")}), nil,
		[]any{map[string]any{"role": "officer", "passRule": "one", "deadlineBusinessDays": 3}})
	id := w.submission(req, w.p1)
	d := w.call(w.rep, 200, "PUT", "/submissions/"+id+"/draft", 1, map[string]any{"data": map[string]any{"name": "A", "memo": "残る"}})
	d = w.call(w.rep, 200, "POST", "/submissions/"+id+"/submit", versionOf(d), nil)
	v2 := w.call(w.admin, 200, "POST", "/requirements/"+req+"/revise", 0, map[string]any{
		"requirement": w.settings("誓約書", v1, nil), "baseFormVersionId": v1, "notify": false,
		"schema": obj(map[string]any{"name": text("名前")}), "uiSchema": map[string]any{}})["formVersionId"].(string)

	got := w.call(w.rep, 200, "GET", "/submissions/"+id, 0, nil)
	if got["formVersionId"] != v1 || versionOf(got) != versionOf(d) || got["data"].(map[string]any)["memo"] != "残る" {
		t.Fatalf("審査待ちの提出が変わった: %v", got)
	}
	if f := w.call(w.rep, 200, "GET", "/submissions/"+id+"/form", 0, nil); f["formVersionId"] != v1 {
		t.Fatalf("審査待ちの様式: %v", f)
	}
	d = w.call(w.rep, 200, "POST", "/submissions/"+id+"/withdraw", versionOf(d), nil)
	if d["formVersionId"] != v2 || d["data"].(map[string]any)["memo"] != nil {
		t.Fatalf("取り下げのあとの下書き: %v", d)
	}
	w.call(w.rep, 200, "POST", "/submissions/"+id+"/submit", versionOf(d), nil)
}
