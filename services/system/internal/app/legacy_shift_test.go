package app_test

import (
	"net/http"
	"testing"
)

// 旧 Hono の希望・受付期間・日程・受付設定・組織図の URL が Go で応答し、権限（401・403・200）と応答の形が旧と同じことを確かめる
func TestLegacyShiftAndOrgInGo(t *testing.T) {
	ts, exec := goAuthServer(t)
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('member@example.test', '部員', now() - interval '1 hour')`)

	anon := newClient(t, ts)
	for _, p := range []string{"/api/app/availability", "/api/app/org-chart", "/api/app/me/profile", "/api/admin/availability/status", "/api/admin/scopes"} {
		if res, _ := anon.do("GET", p, nil); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("anon GET %s = %d, want 401", p, res.StatusCode)
		}
	}
	if res, _ := anon.do("PUT", "/api/app/availability", map[string]any{"entries": []any{}}); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("anon PUT availability = %d, want 401", res.StatusCode)
	}

	member := newClient(t, ts)
	member.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "member@example.test"})
	admin := newClient(t, ts)
	admin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "admin@example.test"})

	// 本人の画面（一般の部員も本人のものは見られる）
	res, v := member.do("GET", "/api/app/availability", nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("member availability = %d %v", res.StatusCode, v)
	}
	for _, k := range []string{"period", "open", "departments", "days", "slots", "entries"} {
		if _, ok := v[k]; !ok {
			t.Errorf("availability view missing %q: %v", k, v)
		}
	}
	// 受付中の部門がない人は、旧 Hono と同じく period_closed（403）
	if res, _ := member.do("PUT", "/api/app/availability", map[string]any{"entries": []any{}}); res.StatusCode != http.StatusForbidden {
		t.Errorf("member save own (no open dept) = %d, want 403", res.StatusCode)
	}

	// 管理者だけの画面・更新
	for _, p := range []string{"/api/admin/availability/status", "/api/admin/scopes", "/api/admin/settings/availability-period"} {
		if res, _ := member.do("GET", p, nil); res.StatusCode != http.StatusForbidden {
			t.Errorf("member GET %s = %d, want 403", p, res.StatusCode)
		}
		if res, _ := admin.do("GET", p, nil); res.StatusCode != http.StatusOK {
			t.Errorf("admin GET %s = %d, want 200", p, res.StatusCode)
		}
	}
	if res, _ := member.do("PUT", "/api/admin/event-days", map[string]any{"days": []string{"2026-11-07"}}); res.StatusCode != http.StatusForbidden {
		t.Errorf("member PUT event-days = %d, want 403", res.StatusCode)
	}
	if res, _ := admin.do("PUT", "/api/admin/scopes/department/999999", map[string]any{"opensAt": nil, "closesAt": nil}); res.StatusCode != http.StatusNotFound {
		t.Errorf("admin PUT missing scope = %d, want 404", res.StatusCode)
	}
	if res, _ := admin.do("PUT", "/api/admin/scopes/unknown/1", map[string]any{}); res.StatusCode != http.StatusNotFound {
		t.Errorf("admin PUT bad scope type = %d, want 404", res.StatusCode)
	}
	if res, _ := admin.do("PUT", "/api/admin/event-days", map[string]any{"days": []string{"not-a-day"}}); res.StatusCode != http.StatusBadRequest {
		t.Errorf("admin PUT bad event-day = %d, want 400", res.StatusCode)
	}
	if res, _ := member.do("GET", "/api/admin/users/1/availability", nil); res.StatusCode != http.StatusForbidden {
		t.Errorf("member GET user availability = %d, want 403", res.StatusCode)
	}
	if res, _ := admin.do("GET", "/api/admin/users/999999/availability", nil); res.StatusCode != http.StatusNotFound {
		t.Errorf("admin GET missing user availability = %d, want 404", res.StatusCode)
	}

	// 組織図（所属のある一般の部員も見られる）
	exec(`INSERT INTO license_group_member (person_id, group_code, title) SELECT id, 'executive', '一般' FROM person WHERE email = 'member@example.test'`)
	res, c := member.do("GET", "/api/app/org-chart", nil)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("member org-chart = %d %v", res.StatusCode, c)
	}
	for _, k := range []string{"departments", "unassigned", "totals", "deputies", "directReports"} {
		if _, ok := c[k]; !ok {
			t.Errorf("org chart missing %q: %v", k, c)
		}
	}
	if res, p := member.do("GET", "/api/app/me/profile", nil); res.StatusCode != http.StatusOK || p["roles"] == nil {
		t.Errorf("profile = %d %v", res.StatusCode, p)
	}
	if res, _ := member.do("PUT", "/api/admin/org/leadership", map[string]any{"deputyIds": []int{}}); res.StatusCode != http.StatusForbidden {
		t.Errorf("member PUT leadership = %d, want 403", res.StatusCode)
	}
	// 代表がいないのに副代表がいるのは 400（空にするのは 200）
	if res, _ := admin.do("PUT", "/api/admin/org/leadership", map[string]any{"deputyIds": []int{1}}); res.StatusCode != http.StatusBadRequest {
		t.Errorf("admin PUT deputy without representative = %d, want 400", res.StatusCode)
	}
	if res, _ := admin.do("PUT", "/api/admin/org/leadership", map[string]any{"deputyIds": []int{}}); res.StatusCode != http.StatusOK {
		t.Errorf("admin PUT empty leadership = %d, want 200", res.StatusCode)
	}
}

// 希望の未提出者への通知（22-FR-54）: 管理者だけが送れ、受信箱に届く。提出済みの人には届かない
func TestRemindAvailabilityReachesInbox(t *testing.T) {
	ts, exec := goAuthServer(t)
	exec(`INSERT INTO users (id, email, name, is_admin) VALUES (8001, 'admin@example.test', '管理者', true)`)
	exec(`INSERT INTO users (id, email, name, activated_at) VALUES (8002, 'member@example.test', '部員', now() - interval '1 hour')`)
	exec(`INSERT INTO users (id, email, name, activated_at, availability_submitted_at) VALUES (8003, 'done@example.test', '提出済み', now() - interval '1 hour', now())`)
	exec(`INSERT INTO departments (id, name) VALUES (801, '総務部')`)
	exec(`INSERT INTO posts (id, department_id, name) VALUES (801, 801, '受付')`)
	exec(`INSERT INTO user_roles (user_id, department_id) VALUES (8002, 801), (8003, 801)`)
	login := func(email string) *client {
		c := newClient(t, ts)
		c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": email})
		return c
	}
	admin, member := login("admin@example.test"), login("member@example.test")
	login("done@example.test")
	const path = "/api/v1/admin/availability/remind"
	if code, _ := anyDo(member, "POST", path, map[string]any{}); code != http.StatusForbidden {
		t.Errorf("member remind = %d, want 403", code)
	}
	// 受付の前は、だれにも送らない
	if code, v := anyDo(admin, "POST", path, map[string]any{}); code != http.StatusOK || asMap(t, v)["sent"] != float64(0) {
		t.Errorf("remind before opening = %d %v", code, v)
	}
	exec(`INSERT INTO scope_settings (scope_type, scope_id, opens_at, closes_at) VALUES ('department', 801, now() - interval '1 day', now() + interval '1 day')`)
	if code, v := anyDo(admin, "POST", path, map[string]any{"departmentId": 801}); code != http.StatusOK || asMap(t, v)["sent"] != float64(1) {
		t.Fatalf("remind = %d %v, want 1", code, v)
	}
	code, v := anyDo(member, "GET", "/api/v1/inbox", nil)
	if items := asList(t, v); code != http.StatusOK || len(items) != 1 || asMap(t, items[0])["link"] != "/staff/shifts/requests" {
		t.Errorf("inbox = %d %v", code, v)
	}
}
