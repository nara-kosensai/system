package app_test

import (
	"net/http"
	"testing"
	"time"
)

// 旧 Hono の割り当て（/api/admin/assign…）の入口の規則を、Go の経路で確かめる:
// ログインしていない人は 401、管理者でない人は 403、初回確認が済んでいない人は 403 onboarding_required。
// 管理者には旧と同じ形の応答（空は []、実行がなければ null）を返し、ソルバーが設定されていなければ実行は failed になる。
func TestShiftAssignAccessAndShapeInGo(t *testing.T) {
	ts, exec := goAuthServer(t)
	exec(`INSERT INTO users (id, email, name, is_admin, first_login_confirmed_at, activated_at) VALUES (8201, 'assign-admin@example.test', '管理者', true, now() - interval '1 day', now() - interval '1 hour')`)
	exec(`INSERT INTO users (id, email, name, is_admin, activated_at) VALUES (8202, 'assign-unconfirmed@example.test', '未確認', true, now() - interval '1 hour')`)
	exec(`INSERT INTO users (id, email, name, first_login_confirmed_at, activated_at) VALUES (8203, 'assign-member@example.test', '部員', now() - interval '1 day', now() - interval '1 hour')`)
	exec(`INSERT INTO departments (id, name) VALUES (8301, '本部')`)

	paths := []struct{ method, path string }{
		{"GET", "/api/admin/assign"}, {"GET", "/api/admin/assign/board"},
		{"GET", "/api/admin/assign/run"}, {"POST", "/api/admin/assign/run"},
		{"POST", "/api/admin/assign/confirm"}, {"POST", "/api/admin/assign/assignments"},
		{"DELETE", "/api/admin/assign/assignments/1/2"}, {"PUT", "/api/admin/assign/assignments/1/2/lock"},
	}
	anon := newClient(t, ts)
	for _, r := range paths {
		if code, _ := anyDo(anon, r.method, r.path, map[string]any{}); code != http.StatusUnauthorized {
			t.Errorf("anon %s %s = %d, want 401", r.method, r.path, code)
		}
	}

	member := newClient(t, ts)
	member.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "assign-member@example.test"})
	for _, r := range paths {
		if code, _ := anyDo(member, r.method, r.path, map[string]any{}); code != http.StatusForbidden {
			t.Errorf("member %s %s = %d, want 403", r.method, r.path, code)
		}
	}

	unconfirmed := newClient(t, ts)
	unconfirmed.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "assign-unconfirmed@example.test"})
	code, v := anyDo(unconfirmed, "GET", "/api/admin/assign", nil)
	if code != http.StatusForbidden || errCode(v) != "onboarding_required" {
		t.Errorf("unconfirmed admin = %d %v, want 403 onboarding_required", code, v)
	}

	admin := newClient(t, ts)
	admin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "assign-admin@example.test"})
	if code, v := anyDo(admin, "GET", "/api/admin/assign", nil); code != http.StatusOK {
		t.Errorf("admin state = %d %v", code, v)
	} else {
		m := asMap(t, v)
		for _, k := range []string{"assignments", "published", "excludedSlotIds", "shortages", "violations"} {
			if _, ok := m[k].([]any); !ok {
				t.Errorf("state.%s = %v, want an empty list (not null)", k, m[k])
			}
		}
	}
	if code, v := anyDo(admin, "GET", "/api/admin/assign/board", nil); code != http.StatusOK {
		t.Errorf("admin board = %d %v", code, v)
	} else {
		m := asMap(t, v)
		if _, ok := m["versions"].(map[string]any); !ok {
			t.Errorf("board.versions = %v", m["versions"])
		}
	}
	if code, v := anyDo(admin, "GET", "/api/admin/assign/run", nil); code != http.StatusOK || v != nil {
		t.Errorf("latest run with none = %d %v, want 200 null", code, v)
	}
	if code, _ := anyDo(admin, "PUT", "/api/admin/assign/assignments/1/1/lock", map[string]any{}); code != http.StatusBadRequest {
		t.Errorf("lock without a value = %d, want 400", code)
	}
	if code, v := anyDo(admin, "POST", "/api/admin/assign/run", map[string]any{"departmentId": 9999}); code != http.StatusBadRequest || errCode(v) != "unknown_department" {
		t.Errorf("run unknown department = %d %v", code, v)
	}
	if code, v := anyDo(admin, "POST", "/api/admin/assign/run", map[string]any{"departmentId": 8301, "timeLimitSeconds": 1}); code != http.StatusBadRequest {
		t.Errorf("run with bad time limit = %d %v, want 400", code, v)
	}
	if code, v := anyDo(admin, "POST", "/api/admin/assign/run", map[string]any{"departmentId": 8301}); code != http.StatusAccepted {
		t.Fatalf("run = %d %v, want 202", code, v)
	} else if m := asMap(t, v); m["status"] != "running" || m["departmentId"] != float64(8301) || m["proposal"] != nil {
		t.Errorf("run body = %v", m)
	}
	// ソルバーが設定されていないので、実行は failed として残る（ミリ秒つきの時刻の形も確かめる）
	var latest map[string]any
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, v := anyDo(admin, "GET", "/api/admin/assign/run?departmentId=8301", nil)
		if m, ok := v.(map[string]any); ok && m["status"] == "failed" {
			latest = m
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if latest == nil {
		t.Fatal("run did not fail with the solver unconfigured")
	}
	if latest["error"] != "solver is not configured" {
		t.Errorf("error = %v", latest["error"])
	}
	// 旧と同じ見え方: ミリ秒つき UTC の ISO（2026-11-07T00:00:00.000Z の形）
	if s, _ := latest["startedAt"].(string); len(s) != 24 || s[19] != '.' || s[23] != 'Z' {
		t.Errorf("startedAt = %q, want an ISO string with milliseconds", s)
	}
}
