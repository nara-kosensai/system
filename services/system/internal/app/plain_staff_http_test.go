package app_test

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

// 平の実行委員（部門に所属しているだけの人）は、審査と管理の画面のデータを読めない。
// 審査の画面のデータは、役割表に載っている審査の担当と管理者だけが読める（13-FR-30）。
func TestPlainStaffCannotReadReviewOrAdminHTTP(t *testing.T) {
	srv, pool := goAuthServerSrv(t, false, map[string]string{"DB_APP_ROLE": "hr_app"})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"plain", "reviewer"} {
		exec(`INSERT INTO users (email, name, activated_at) VALUES ($1, $2, now() - interval '1 hour')`, n+"@example.test", n)
	}
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)
	fy, dept, org, p, tpl, ver, req, sub := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9501, '今年度', true)`, fy)
	exec(`INSERT INTO department (id, name) VALUES ($1, '所管部門')`, dept)
	// 二人とも、参加を所管する部門の実行委員。違いは審査の担当かどうかだけ
	exec(`INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position)
SELECT gen_random_uuid(), id, $1, $2, 'member' FROM person WHERE email IN ('plain@example.test', 'reviewer@example.test')`, fy, dept)
	exec(`INSERT INTO role_assignment (fiscal_year_id, role, person_id) SELECT $1, 'officer', id FROM person WHERE email = 'reviewer@example.test'`, fy)
	exec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体A', 'club')`, org)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, owner_department_id) VALUES ($1, $2, $3, 'shop', 'A店', $4)`, p, org, fy, dept)
	exec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, 'f', now())`, tpl)
	exec(`INSERT INTO form_version (id, template_id, number, schema, ui_schema, published_at) VALUES ($1, $2, 1, '{"type":"object","properties":{}}', '{}', now())`, ver, tpl)
	exec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, status, created_at, target_kinds) VALUES ($1, $2, '届', $3, true, 'published', now(), '{}')`, req, fy, ver)
	exec(`INSERT INTO review_stage (requirement_id, position, role, pass_rule, deadline_business_days) VALUES ($1, 1, 'officer', 'one', 3)`, req)
	exec(`INSERT INTO submission (id, requirement_id, participation_id, status, current_stage, updated_at, submitted_at) VALUES ($1, $2, $3, 'submitted', 1, now(), now())`, sub, req, p)

	login := func(n string) *client {
		c := newClient(t, ts)
		c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": n + "@example.test"})
		return c
	}
	plain, reviewer, admin := login("plain"), login("reviewer"), login("admin")
	want := func(who string, c *client, status int, method, path string, body any) {
		t.Helper()
		if r := wsCall(t, c, method, path, nil, body); r.status != status {
			t.Errorf("%s %s %s: %d（期待 %d） %s", who, method, path, r.status, status, r.body)
		}
	}

	// メニューの出し分けの元
	for _, c := range []struct {
		who string
		c   *client
		ok  bool
	}{{"平", plain, false}, {"審査の担当", reviewer, true}} {
		var m map[string]any
		if err := json.Unmarshal(wsCall(t, c.c, "GET", "/api/v1/me/review-summary", nil, nil).body, &m); err != nil {
			t.Fatal(err)
		}
		if m["reviewer"] != c.ok || m["staff"] != c.ok {
			t.Errorf("%s の審査の立場: %v", c.who, m)
		}
	}

	// 審査の画面（状況・フォームごとの表・審査・出力）
	for _, path := range []string{
		"/api/v1/fiscal-years/" + fy.String() + "/submission-matrix",
		"/api/v1/requirements/" + req.String() + "/submissions-table",
		"/api/v1/submissions/" + sub.String() + "/review-context",
	} {
		want("平", plain, 404, "GET", path, nil)
		want("審査の担当", reviewer, 200, "GET", path, nil)
		want("管理者", admin, 200, "GET", path, nil)
	}
	want("平", plain, 404, "GET", "/api/v1/submissions/"+sub.String(), nil)
	export := map[string]any{"kind": "exhibitor-list-pdf", "fiscalYearId": fy}
	want("平", plain, 404, "POST", "/api/v1/exports", export)
	want("審査の担当", reviewer, 202, "POST", "/api/v1/exports", export)

	// 管理の画面。審査の担当にも出さない
	for _, path := range []string{
		"/api/admin/activation", "/api/admin/users", "/api/admin/departments", "/api/admin/posts", "/api/admin/slots",
		"/api/admin/units", "/api/admin/scopes", "/api/admin/assign", "/api/admin/assign/board", "/api/admin/availability/status",
		"/api/admin/buddycom/status", "/api/admin/buddycom/periods", "/api/admin/progress", "/api/admin/audit",
		"/api/v1/staging-access", "/api/v1/form-templates", "/api/v1/reviewer-roles", "/api/v1/admin/dual-control",
		"/api/v1/invite-links/unused-people", "/api/v1/requirements/" + req.String(),
		"/api/v1/fiscal-years/" + fy.String() + "/participations", "/api/v1/fiscal-years/" + fy.String() + "/requirements",
	} {
		want("平", plain, 403, "GET", path, nil)
		want("審査の担当", reviewer, 403, "GET", path, nil)
	}
}
