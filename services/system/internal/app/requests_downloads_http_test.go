package app_test

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// 参加の申請の承認・代表者が抜ける決まり・PDF 以外の出力の制限・一括削除の口を、
// 行レベルセキュリティの効く接続（hr_app）の HTTP で通して確かめる（10-FR-53・54・73、13-FR-29）。
func TestRequestsAndDownloadsHTTP(t *testing.T) {
	srv, pool := goAuthServerSrv(t, false, map[string]string{"DB_APP_ROLE": "hr_app"})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	str := func(sql string, args ...any) (s string) {
		t.Helper()
		if err := pool.QueryRow(t.Context(), sql, args...).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	for _, n := range []string{"rep", "new", "staff"} {
		exec(`INSERT INTO users (email, name, activated_at) VALUES ($1, $2, now() - interval '1 hour')`, n+"@example.test", n)
	}
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)
	fy, dept, org, p := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9401, '今年度', true)`, fy)
	exec(`INSERT INTO department (id, name) VALUES ($1, '所管部門')`, dept)
	exec(`INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position) SELECT gen_random_uuid(), id, $1, $2, 'member' FROM person WHERE email = 'staff@example.test'`, fy, dept)
	// 審査の出力を使えるのは、審査の担当と管理者（13-FR-30）
	exec(`INSERT INTO role_assignment (fiscal_year_id, role, person_id) SELECT $1, 'officer', id FROM person WHERE email = 'staff@example.test'`, fy)
	exec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体A', 'club')`, org)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, owner_department_id) VALUES ($1, $2, $3, 'shop', 'A店', $4)`, p, org, fy, dept)
	exec(`INSERT INTO membership (id, participation_id, person_id, role) SELECT gen_random_uuid(), $1, id, 'representative' FROM person WHERE email = 'rep@example.test'`, p)
	tpl, ver, req := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, 'f', now())`, tpl)
	exec(`INSERT INTO form_version (id, template_id, number, schema, ui_schema, published_at) VALUES ($1, $2, 1, '{"type":"object","properties":{}}', '{}', now())`, ver, tpl)
	exec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, status, created_at, target_kinds) VALUES ($1, $2, '届', $3, true, 'published', now(), '{shop}')`, req, fy, ver)
	exec(`INSERT INTO submission (id, requirement_id, participation_id, status, updated_at) VALUES (gen_random_uuid(), $1, $2, 'not_started', now())`, req, p)
	login := func(n string) *client {
		c := newClient(t, ts)
		c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": n + "@example.test"})
		return c
	}
	rep, newcomer, staff, admin := login("rep"), login("new"), login("staff"), login("admin")
	exec(`UPDATE person SET affiliation = 'student', microsoft_linked = true WHERE email IN ('new@example.test', 'rep@example.test')`)
	call := func(c *client, want int, method, path string, body any) map[string]any {
		t.Helper()
		r := wsCall(t, c, method, "/api/v1"+path, nil, body)
		if r.status != want {
			t.Fatalf("%s %s: %d（期待 %d） %s", method, path, r.status, want, r.body)
		}
		var m map[string]any
		_ = json.Unmarshal(r.body, &m)
		return m
	}

	// ---- 届いている参加の申請の承認。コードを使った人は、一括削除の一覧に出ない ----
	exec(`INSERT INTO membership_request (id, participation_id, person_id, requested_at) SELECT gen_random_uuid(), $1, id, now() FROM person WHERE email = 'new@example.test'`, p)
	exec(`UPDATE person SET invite_code_used_at = now() WHERE email = 'new@example.test'`)
	call(newcomer, 403, "GET", "/participations/"+p.String()+"/membership-requests", nil)
	reqs := wsRows(t, wsCall(t, rep, "GET", "/api/v1/participations/"+p.String()+"/membership-requests", nil, nil))
	if len(reqs) != 1 {
		t.Fatalf("申請: %v", reqs)
	}
	mid := call(rep, 201, "POST", "/participations/"+p.String()+"/membership-requests/"+reqs[0]["id"].(string)+"/approve", map[string]any{"role": "member"})["id"].(string)

	// ---- 代表者は抜けられない（退会も） ----
	repM := str(`SELECT m.id::text FROM membership m JOIN person p ON p.id = m.person_id WHERE p.email = 'rep@example.test'`)
	leave := "/me/participations/" + p.String() + "/memberships/" + repM
	if m := call(rep, 409, "DELETE", leave, nil); m["rule"] != "representative-admin-only" {
		t.Fatalf("ただ一人の代表者が抜ける: %v", m)
	}
	if m := call(rep, 409, "POST", "/me/withdraw", map[string]any{"confirm": true}); !strings.HasSuffix(m["type"].(string), "representative-admin-only") {
		t.Fatalf("ただ一人の代表者の退会: %v", m)
	}

	// ---- 出力: 管理者でなければ PDF だけ ----
	csvs := []string{"/organizations/" + org.String() + "/roster.csv?edition=" + fy.String(), "/requirements/" + req.String() + "/survey-responses.csv",
		"/requirements/" + req.String() + "/survey-responses.xlsx", "/fiscal-years/" + fy.String() + "/submission-matrix.csv"}
	for _, u := range csvs {
		call(rep, 403, "GET", u, nil)
		call(staff, 403, "GET", u, nil)
		call(admin, 200, "GET", u, nil)
	}
	export := func(kind string) map[string]any {
		return map[string]any{"kind": kind, "fiscalYearId": fy, "requirementId": req}
	}
	for _, k := range []string{"exhibitor-list", "documents-zip"} {
		call(staff, 404, "POST", "/exports", export(k))
		call(admin, 202, "POST", "/exports", export(k))
	}
	for _, k := range []string{"exhibitor-list-pdf", "name-tags", "shop-signs"} {
		call(staff, 202, "POST", "/exports", export(k))
		call(rep, 404, "POST", "/exports", export(k))
	}

	// ---- 代表者を変えられるのは管理者だけ ----
	role := "/participations/" + p.String() + "/memberships/" + mid + "/role"
	if m := call(rep, 409, "PUT", role, map[string]any{"role": "representative"}); m["rule"] != "representative-admin-only" {
		t.Fatalf("代表者が別の人を代表者にする: %v", m)
	}
	// 模擬店の代表者は学年の登録が要る。管理者の操作でも同じ（10-FR-43）
	if m := call(admin, 409, "PUT", role, map[string]any{"role": "representative"}); m["rule"] != "grade-required" {
		t.Fatalf("学年が未登録の代表者: %v", m)
	}
	exec(`INSERT INTO person_term (person_id, fiscal_year_id, grade) SELECT person_id, $2, 3 FROM membership WHERE id = $1`, mid, fy)
	call(admin, 204, "PUT", role, map[string]any{"role": "representative"})
	if m := call(rep, 409, "DELETE", leave, nil); m["rule"] != "representative-admin-only" {
		t.Fatalf("後任がいても、自分では抜けられない: %v", m)
	}
	call(admin, 204, "DELETE", "/participations/"+p.String()+"/memberships/"+repM, nil)

	// ---- 一度もコードを使っていない人の一括削除 ----
	call(staff, 403, "GET", "/invite-links/unused-people", nil)
	call(staff, 403, "POST", "/invite-links/unused-people/delete", map[string]any{"personIds": []string{uuid.NewString()}})
	list := wsRows(t, wsCall(t, admin, "GET", "/api/v1/invite-links/unused-people", nil, nil))
	ids := map[string]string{}
	for _, r := range list {
		ids[r["email"].(string)] = r["personId"].(string)
		if r["email"] == "staff@example.test" && len(r["belongs"].([]any)) != 1 {
			t.Fatalf("所属の名前: %v", r)
		}
	}
	if len(ids) != 2 || ids["rep@example.test"] == "" || ids["staff@example.test"] == "" {
		t.Fatalf("一度も使っていない人: %v", list)
	}
	if m := call(admin, 200, "POST", "/invite-links/unused-people/delete", map[string]any{"personIds": []string{ids["rep@example.test"]}}); m["deleted"] != float64(1) {
		t.Fatalf("削除: %v", m)
	}
	call(rep, 401, "GET", "/me", nil)
}
