package app_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
)

// 追加項目・お知らせの予約と既読を、行レベルセキュリティの効く接続（hr_app）の HTTP で通して確かめる
// （10-FR-21・11-FR-10・12-FR-32〜34）。
func TestExtraAnnounceHTTP(t *testing.T) {
	srv, pool := goAuthServerSrv(t, false, map[string]string{"DB_APP_ROLE": "hr_app"})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range []struct{ email, name string }{
		{"rep@example.test", "代表"}, {"member@example.test", "構成員"}, {"owner@example.test", "所管の職員"},
		{"staff2@example.test", "ほかの部門の職員"}, {"other@example.test", "別の団体の代表"},
	} {
		exec(`INSERT INTO users (email, name, activated_at) VALUES ($1, $2, now() - interval '1 hour')`, u.email, u.name)
	}
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)
	fy, dept, dept2, org, org2, p1, p2 := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9301, '今年度', true)`, fy)
	exec(`INSERT INTO department (id, name) VALUES ($1, '所管部門'), ($2, 'ほかの部門')`, dept, dept2)
	exec(`INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position)
SELECT gen_random_uuid(), id, $1, CASE WHEN email = 'owner@example.test' THEN $2::uuid ELSE $3::uuid END, 'member'
FROM person WHERE email IN ('owner@example.test', 'staff2@example.test')`, fy, dept, dept2)
	// お知らせを送れるのは、役割表に載っている人と管理者（12-FR-31）
	exec(`INSERT INTO role_assignment (fiscal_year_id, role, person_id) SELECT $1, 'officer', id FROM person WHERE email = 'staff2@example.test'`, fy)
	exec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体A', 'club'), ($2, '団体B', 'club')`, org, org2)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, owner_department_id) VALUES ($1, $2, $3, 'shop', 'A店', $4)`, p1, org, fy, dept)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', 'B店')`, p2, org2, fy)
	for _, m := range []struct {
		p           uuid.UUID
		email, role string
	}{{p1, "rep@example.test", "representative"}, {p1, "member@example.test", "member"}, {p2, "other@example.test", "representative"}} {
		exec(`INSERT INTO membership (id, participation_id, person_id, role) SELECT gen_random_uuid(), $1, id, $3 FROM person WHERE email = $2`, m.p, m.email, m.role)
	}
	login := func(email string) *client {
		c := newClient(t, ts)
		c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": email})
		return c
	}
	rep, member, owner, staff2, other, admin := login("rep@example.test"), login("member@example.test"), login("owner@example.test"),
		login("staff2@example.test"), login("other@example.test"), login("admin@example.test")
	call := func(c *client, want int, method, path string, hdr map[string]string, body any) map[string]any {
		t.Helper()
		r := wsCall(t, c, method, "/api/v1"+path, hdr, body)
		if r.status != want {
			t.Fatalf("%s %s: %d（期待 %d） %s", method, path, r.status, want, r.body)
		}
		var m map[string]any
		_ = json.Unmarshal(r.body, &m)
		return m
	}
	count := func(sql string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	var repID string
	if err := pool.QueryRow(context.Background(), `SELECT id::text FROM person WHERE email = 'rep@example.test'`).Scan(&repID); err != nil {
		t.Fatal(err)
	}

	// ---- 追加項目と、フォームの対象の条件 ----
	def := map[string]any{"schema": map[string]any{"type": "object", "required": []string{"cook"}, "properties": map[string]any{
		"cook": map[string]any{"type": "boolean", "title": "調理"}, "place": map[string]any{"type": "string", "x-editableBy": "reviewer"}}}, "uiSchema": map[string]any{}}
	call(admin, 204, "PUT", "/fiscal-years/"+fy.String()+"/participation-extra-schemas/shop", nil, def)
	tpl, ver, req := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, '衛生', now())`, tpl)
	exec(`INSERT INTO form_version (id, template_id, number, schema, ui_schema, published_at) VALUES ($1, $2, 1, '{"type":"object","properties":{}}', '{}', now())`, ver, tpl)
	exec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, status, created_at, target_kinds, target_conditions)
VALUES ($1, $2, '調理の届', $3, true, 'published', now(), '{shop}', '[{"key":"cook","values":["true"]}]')`, req, fy, ver)
	extra := "/participations/" + p1.String() + "/extra"
	got := call(rep, 200, "GET", extra, nil, nil)
	if got["canEdit"] != true || got["staffSide"] != false {
		t.Fatalf("代表の追加項目: %v", got)
	}
	if m := call(member, 200, "GET", extra, nil, nil); m["canEdit"] != false {
		t.Fatalf("構成員の追加項目: %v", m)
	}
	call(other, 404, "GET", extra, nil, nil)
	tag := map[string]string{"If-Match": `"` + strconv.Itoa(int(got["version"].(float64))) + `"`}
	call(member, 403, "PUT", extra, tag, map[string]any{"data": map[string]any{"cook": true}})
	call(rep, 422, "PUT", extra, tag, map[string]any{"data": map[string]any{"cook": "はい"}})
	saved := call(rep, 200, "PUT", extra, tag, map[string]any{"data": map[string]any{"cook": true, "place": "勝手な場所"}})
	if d := saved["data"].(map[string]any); d["cook"] != true || d["place"] != nil {
		t.Fatalf("保存した答え（委員会の項目は書けない）: %v", d)
	}
	call(rep, 412, "PUT", extra, tag, map[string]any{"data": map[string]any{"cook": false}})
	// 答えが条件に合ったので、提出が作られる（outbox の購読）
	if _, err := srv.Dispatcher.DispatchBatch(tx.WithSystem(t.Context()), 100); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*)::int FROM submission WHERE requirement_id = $1 AND participation_id = $2`, req, p1); n != 1 {
		t.Fatalf("条件に合う参加の提出: %d", n)
	}
	if n := count(`SELECT count(*)::int FROM submission WHERE requirement_id = $1 AND participation_id = $2`, req, p2); n != 0 {
		t.Fatalf("条件に合わない参加の提出: %d", n)
	}

	// ---- お知らせ ----
	cond := []map[string]any{{"kind": "participation_kind", "participationKind": "shop", "conditions": []map[string]any{{"key": "cook", "values": []string{"true"}}}}}
	send := func(want int, more map[string]any) map[string]any {
		body := map[string]any{"fiscalYearId": fy, "title": "衛生の説明会", "targets": cond, "dryRun": false}
		for k, v := range more {
			body[k] = v
		}
		return call(staff2, want, "POST", "/announcements", nil, body)
	}
	if n := send(200, map[string]any{"dryRun": true})["recipientCount"]; n != float64(2) {
		t.Fatalf("条件つきの宛先の数: %v", n)
	}
	sent := send(200, nil)["announcementId"].(string)
	send(400, map[string]any{"scheduledAt": time.Now().Add(-time.Hour).Format(time.RFC3339)})
	plan := send(200, map[string]any{"scheduledAt": time.Now().Add(time.Hour).Format(time.RFC3339)})["announcementId"].(string)
	call(owner, 404, "POST", "/announcements/"+plan+"/cancel", nil, nil)
	call(staff2, 204, "POST", "/announcements/"+plan+"/cancel", nil, nil)
	call(staff2, 409, "POST", "/announcements/"+plan+"/cancel", nil, nil)
	call(owner, 404, "GET", "/announcements/"+sent+"/recipients", nil, nil)
	exec(`UPDATE inbox_item SET read_at = now() WHERE announcement_id = $1 AND person_id = $2`, sent, repID)
	items := call(staff2, 200, "GET", "/announcements/"+sent+"/recipients", nil, nil)["items"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["read"] != false || items[1].(map[string]any)["displayName"] != "代表" {
		t.Fatalf("宛先と既読（未読が先）: %v", items)
	}
	hist := call(staff2, 200, "GET", "/announcements?fiscalYearId="+fy.String(), nil, nil)["items"].([]any)
	states := map[string]any{}
	for _, h := range hist {
		m := h.(map[string]any)
		states[m["status"].(string)] = m["readCount"]
	}
	if len(hist) != 2 || states["sent"] != float64(1) || states["canceled"] != nil {
		t.Fatalf("履歴: %v", hist)
	}
	opts := call(staff2, 200, "GET", "/announcements/target-options?fiscalYearId="+fy.String(), nil, nil)
	if len(opts["participations"].([]any)) != 2 || len(opts["fields"].([]any)) != 1 {
		t.Fatalf("対象の選択肢: %v", opts)
	}
	call(rep, 403, "GET", "/announcements/target-options?fiscalYearId="+fy.String(), nil, nil)
}
