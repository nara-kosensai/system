package app_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"testing"
)

// 旧 Hono の部門・課・班・持ち場・枠の URL（admin の routes.ts）と本人のシフト（myShifts.ts）が、
// Go で同じ応答（形・状態コード・権限・エラーの code・重なりと削除の連鎖）を返すことを確かめる。
// 人の旧 ID は固定（表に直接入れる割り当てや役職のため）。

// anyDo は JSON の配列も読める要求（client.do は object だけ読む）。
func anyDo(c *client, method, path string, body any) (int, any) {
	c.t.Helper()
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
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var v any
	_ = json.Unmarshal(raw, &v)
	return res.StatusCode, v
}

func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("want object, got %v", v)
	}
	return m
}

func asList(t *testing.T, v any) []any {
	t.Helper()
	l, ok := v.([]any)
	if !ok {
		t.Fatalf("not a list: %v", v)
	}
	return l
}

func idOf(t *testing.T, v any) int {
	t.Helper()
	return int(asMap(t, v)["id"].(float64))
}

func errCode(v any) string {
	m, _ := v.(map[string]any)
	s, _ := m["error"].(string)
	return s
}

func TestLegacyMasterAccessInGo(t *testing.T) {
	ts, exec := goAuthServer(t)
	exec(`INSERT INTO users (id, email, name, is_admin) VALUES (8001, 'admin@example.test', '管理者', true)`)
	exec(`INSERT INTO users (id, email, name, activated_at) VALUES (8002, 'member@example.test', '部員', now() - interval '1 hour')`)

	routes := []struct{ method, path string }{
		{"GET", "/api/admin/departments"}, {"POST", "/api/admin/departments"},
		{"PUT", "/api/admin/departments/1"}, {"DELETE", "/api/admin/departments/1"},
		{"POST", "/api/admin/departments/1/units"}, {"GET", "/api/admin/units"},
		{"PUT", "/api/admin/units/1"}, {"DELETE", "/api/admin/units/1"},
		{"POST", "/api/admin/departments/1/posts"}, {"GET", "/api/admin/posts"},
		{"PUT", "/api/admin/posts/1"}, {"DELETE", "/api/admin/posts/1"},
		{"GET", "/api/admin/slots"}, {"POST", "/api/admin/slots/generate"}, {"POST", "/api/admin/slots/copy"},
		{"PUT", "/api/admin/slots/1"}, {"DELETE", "/api/admin/slots"}, {"DELETE", "/api/admin/slots/1"},
	}
	anon := newClient(t, ts)
	for _, r := range routes {
		if code, _ := anyDo(anon, r.method, r.path, map[string]any{}); code != http.StatusUnauthorized {
			t.Errorf("anon %s %s = %d, want 401", r.method, r.path, code)
		}
	}
	member := newClient(t, ts)
	member.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "member@example.test"})
	for _, r := range routes {
		if code, _ := anyDo(member, r.method, r.path, map[string]any{}); code != http.StatusForbidden {
			t.Errorf("member %s %s = %d, want 403", r.method, r.path, code)
		}
	}
	// 本人のシフトは一般の部員も見られる（下書きや他人のものは出ない）
	if code, v := anyDo(member, "GET", "/api/app/shifts", nil); code != http.StatusOK {
		t.Errorf("member shifts = %d %v", code, v)
	} else if m := asMap(t, v); len(m["shifts"].([]any)) != 0 || m["publishedAt"] != nil {
		t.Errorf("member shifts (empty) = %v", m)
	}
	anonShifts := newClient(t, ts)
	if code, _ := anyDo(anonShifts, "GET", "/api/app/shifts", nil); code != http.StatusUnauthorized {
		t.Errorf("anon shifts = %d, want 401", code)
	}
}

// TestLegacyDepartmentsUnitsPostsInGo は部門・課・班・持ち場の作成・変更・削除（検査・409・連鎖）を確かめる。
func TestLegacyDepartmentsUnitsPostsInGo(t *testing.T) {
	ts, exec := goAuthServer(t)
	exec(`INSERT INTO users (id, email, name, is_admin) VALUES (8001, 'admin@example.test', '管理者', true)`)
	exec(`INSERT INTO users (id, email, name, activated_at) VALUES (8002, 'member@example.test', '部員', now() - interval '1 hour')`)
	exec(`INSERT INTO users (id, email, name, activated_at) VALUES (8003, 'other@example.test', '他の部員', now() - interval '1 hour')`)
	admin := newClient(t, ts)
	admin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "admin@example.test"})

	// 部門: 作成（既定の持ち場「全体」も一緒に）・名前の検査・重複
	code, v := anyDo(admin, "POST", "/api/admin/departments", map[string]any{"name": "  受付  "})
	if code != http.StatusCreated {
		t.Fatalf("create department = %d %v", code, v)
	}
	dept := idOf(t, v)
	if m := asMap(t, v); m["name"] != "受付" || m["activatedAt"] != nil {
		t.Errorf("department shape = %v", m)
	}
	if code, v := anyDo(admin, "POST", "/api/admin/departments", map[string]any{"name": "受付"}); code != http.StatusConflict || errCode(v) != "name_taken" {
		t.Errorf("duplicate department = %d %v", code, v)
	}
	if code, v := anyDo(admin, "POST", "/api/admin/departments", map[string]any{"name": "   "}); code != http.StatusBadRequest || errCode(v) != "invalid" {
		t.Errorf("blank department = %d %v", code, v)
	}
	if code, v := anyDo(admin, "POST", "/api/admin/departments", map[string]any{}); code != http.StatusBadRequest {
		t.Errorf("missing name = %d %v", code, v)
	}
	code, v = anyDo(admin, "GET", "/api/admin/posts?departmentId="+strconv.Itoa(dept), nil)
	if code != http.StatusOK || len(v.([]any)) != 1 || asMap(t, v.([]any)[0])["name"] != "全体" {
		t.Errorf("default post 全体 = %d %v", code, v)
	}
	code, v = anyDo(admin, "POST", "/api/admin/departments", map[string]any{"name": "放送"})
	other := idOf(t, v)
	if code != http.StatusCreated {
		t.Fatalf("create second department = %d %v", code, v)
	}
	// 名前の変更: 存在しない・数字でない ID は 404、名前が他にあれば 409
	if code, v := anyDo(admin, "PUT", "/api/admin/departments/"+strconv.Itoa(dept), map[string]any{"name": "受付班"}); code != http.StatusOK || asMap(t, v)["name"] != "受付班" {
		t.Errorf("rename department = %d %v", code, v)
	}
	if code, _ := anyDo(admin, "PUT", "/api/admin/departments/999999", map[string]any{"name": "x"}); code != http.StatusNotFound {
		t.Errorf("rename missing department = %d, want 404", code)
	}
	if code, _ := anyDo(admin, "PUT", "/api/admin/departments/abc", map[string]any{"name": "x"}); code != http.StatusNotFound {
		t.Errorf("rename non-numeric department = %d, want 404", code)
	}
	if code, v := anyDo(admin, "PUT", "/api/admin/departments/"+strconv.Itoa(dept), map[string]any{"name": "放送"}); code != http.StatusConflict || errCode(v) != "name_taken" {
		t.Errorf("rename to taken = %d %v", code, v)
	}

	// 課・班: 部門の検査（400 unknown_department）・重複・変更・削除
	code, v = anyDo(admin, "POST", "/api/admin/departments/999999/units", map[string]any{"name": "一班"})
	if code != http.StatusBadRequest || errCode(v) != "unknown_department" {
		t.Errorf("unit in unknown department = %d %v", code, v)
	}
	code, v = anyDo(admin, "POST", "/api/admin/departments/"+strconv.Itoa(dept)+"/units", map[string]any{"name": "一班"})
	if code != http.StatusCreated || asMap(t, v)["departmentId"] != float64(dept) {
		t.Fatalf("create unit = %d %v", code, v)
	}
	unit1 := idOf(t, v)
	if code, v := anyDo(admin, "POST", "/api/admin/departments/"+strconv.Itoa(dept)+"/units", map[string]any{"name": "一班"}); code != http.StatusConflict || errCode(v) != "name_taken" {
		t.Errorf("duplicate unit = %d %v", code, v)
	}
	code, v = anyDo(admin, "POST", "/api/admin/departments/"+strconv.Itoa(dept)+"/units", map[string]any{"name": "二班"})
	unit2 := idOf(t, v)
	if code != http.StatusCreated {
		t.Fatalf("create unit 2 = %d %v", code, v)
	}
	if code, v := anyDo(admin, "PUT", "/api/admin/units/"+strconv.Itoa(unit2), map[string]any{"name": "一班"}); code != http.StatusConflict || errCode(v) != "name_taken" {
		t.Errorf("rename unit to taken = %d %v", code, v)
	}
	if code, _ := anyDo(admin, "PUT", "/api/admin/units/999999", map[string]any{"name": "x"}); code != http.StatusNotFound {
		t.Errorf("rename missing unit = %d, want 404", code)
	}
	if code, v := anyDo(admin, "GET", "/api/admin/units", nil); code != http.StatusOK || len(v.([]any)) != 2 {
		t.Errorf("list units = %d %v", code, v)
	}
	// 所属者がいる課・班は消せない（409 in_use）。所属者がいなければ消せる
	exec(`INSERT INTO user_roles (user_id, department_id, unit_id) VALUES (8002, $1, $2)`, dept, unit1)
	if code, v := anyDo(admin, "DELETE", "/api/admin/units/"+strconv.Itoa(unit1), nil); code != http.StatusConflict || errCode(v) != "in_use" {
		t.Errorf("delete unit in use = %d %v", code, v)
	}
	if code, v := anyDo(admin, "DELETE", "/api/admin/units/"+strconv.Itoa(unit2), nil); code != http.StatusOK || asMap(t, v)["ok"] != true {
		t.Errorf("delete unit = %d %v", code, v)
	}
	if code, _ := anyDo(admin, "DELETE", "/api/admin/units/"+strconv.Itoa(unit2), nil); code != http.StatusNotFound {
		t.Errorf("delete missing unit = %d, want 404", code)
	}

	// 持ち場: 制限の検査・メンバーと合同の部門の検査・重複・変更（メンバーの置き換え）
	code, v = anyDo(admin, "POST", "/api/admin/departments/"+strconv.Itoa(dept)+"/posts",
		map[string]any{"name": "受付", "restricted": true, "memberIds": []int{}, "sharedDepartmentIds": []int{}})
	if code != http.StatusBadRequest || errCode(v) != "invalid" {
		t.Errorf("restricted post without members = %d %v", code, v)
	}
	code, v = anyDo(admin, "POST", "/api/admin/departments/"+strconv.Itoa(dept)+"/posts",
		map[string]any{"name": "受付", "restricted": true, "memberIds": []int{8003}, "sharedDepartmentIds": []int{}})
	if code != http.StatusBadRequest || errCode(v) != "member_not_in_department" {
		t.Errorf("member outside department = %d %v", code, v)
	}
	code, v = anyDo(admin, "POST", "/api/admin/departments/"+strconv.Itoa(dept)+"/posts",
		map[string]any{"name": "受付", "restricted": false, "memberIds": []int{}, "sharedDepartmentIds": []int{999999}})
	if code != http.StatusBadRequest || errCode(v) != "unknown_department" {
		t.Errorf("unknown shared department = %d %v", code, v)
	}
	// 制限なしの持ち場は、メンバーを残さない（応答も空）。合同の部門は持ち場の部門を除いて残す
	code, v = anyDo(admin, "POST", "/api/admin/departments/"+strconv.Itoa(dept)+"/posts",
		map[string]any{"name": "受付", "restricted": false, "memberIds": []int{8002}, "sharedDepartmentIds": []int{other, dept, other}})
	if code != http.StatusCreated {
		t.Fatalf("create post = %d %v", code, v)
	}
	m := asMap(t, v)
	post := idOf(t, v)
	if m["restricted"] != false || len(m["memberIds"].([]any)) != 0 || len(m["sharedDepartmentIds"].([]any)) != 1 || m["sharedDepartmentIds"].([]any)[0] != float64(other) {
		t.Errorf("post shape = %v", m)
	}
	if code, v := anyDo(admin, "POST", "/api/admin/departments/"+strconv.Itoa(dept)+"/posts",
		map[string]any{"name": "受付", "restricted": false, "memberIds": []int{}, "sharedDepartmentIds": []int{}}); code != http.StatusConflict || errCode(v) != "name_taken" {
		t.Errorf("duplicate post = %d %v", code, v)
	}
	code, v = anyDo(admin, "PUT", "/api/admin/posts/"+strconv.Itoa(post),
		map[string]any{"name": "受付", "restricted": true, "memberIds": []int{8002}, "sharedDepartmentIds": []int{}})
	if code != http.StatusOK {
		t.Fatalf("update post = %d %v", code, v)
	}
	if m := asMap(t, v); m["restricted"] != true || len(m["memberIds"].([]any)) != 1 || m["memberIds"].([]any)[0] != float64(8002) {
		t.Errorf("updated post = %v", m)
	}
	if code, _ := anyDo(admin, "PUT", "/api/admin/posts/999999", map[string]any{"name": "x", "restricted": false, "memberIds": []int{}, "sharedDepartmentIds": []int{}}); code != http.StatusNotFound {
		t.Errorf("update missing post = %d, want 404", code)
	}
	if code, v := anyDo(admin, "GET", "/api/admin/posts?departmentId=abc", nil); code != http.StatusBadRequest || errCode(v) != "bad_request" {
		t.Errorf("bad department filter = %d %v", code, v)
	}
	if code, v := anyDo(admin, "GET", "/api/admin/posts?departmentId=999999", nil); code != http.StatusOK || len(v.([]any)) != 0 {
		t.Errorf("unknown department filter = %d %v", code, v)
	}

	// 部門を消す: 所属者がいれば 409。消すと、課・班・持ち場（外部キーの連鎖）も消える
	if code, v := anyDo(admin, "DELETE", "/api/admin/departments/"+strconv.Itoa(dept), nil); code != http.StatusConflict || errCode(v) != "in_use" {
		t.Errorf("delete department in use = %d %v", code, v)
	}
	exec(`DELETE FROM user_roles WHERE department_id = $1`, dept)
	exec(`INSERT INTO scope_settings (scope_type, scope_id, opens_at, closes_at) VALUES ('department', $1, now(), now() + interval '1 day')`, dept)
	if code, v := anyDo(admin, "DELETE", "/api/admin/departments/"+strconv.Itoa(dept), nil); code != http.StatusOK || asMap(t, v)["ok"] != true {
		t.Errorf("delete department = %d %v", code, v)
	}
	if code, v := anyDo(admin, "GET", "/api/admin/units", nil); code != http.StatusOK || len(v.([]any)) != 0 {
		t.Errorf("units after department delete = %d %v", code, v)
	}
	if code, v := anyDo(admin, "GET", "/api/admin/posts?departmentId="+strconv.Itoa(dept), nil); code != http.StatusOK || len(v.([]any)) != 0 {
		t.Errorf("posts after department delete = %d %v", code, v)
	}
	if code, _ := anyDo(admin, "DELETE", "/api/admin/departments/"+strconv.Itoa(dept), nil); code != http.StatusNotFound {
		t.Errorf("delete missing department = %d, want 404", code)
	}
	if code, _ := anyDo(admin, "DELETE", "/api/admin/posts/abc", nil); code != http.StatusNotFound {
		t.Errorf("delete non-numeric post = %d, want 404", code)
	}
}

// TestLegacySlotsAndMyShiftsInGo は枠の生成・複製・変更・削除（重なり・件数・連鎖）と、本人のシフトを確かめる。
func TestLegacySlotsAndMyShiftsInGo(t *testing.T) {
	ts, exec := goAuthServer(t)
	exec(`INSERT INTO users (id, email, name, is_admin) VALUES (8001, 'admin@example.test', '管理者', true)`)
	exec(`INSERT INTO users (id, email, name, activated_at) VALUES (8002, 'member@example.test', '部員', now() - interval '1 hour')`)
	admin := newClient(t, ts)
	admin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "admin@example.test"})
	member := newClient(t, ts)
	member.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "member@example.test"})

	_, v := anyDo(admin, "POST", "/api/admin/departments", map[string]any{"name": "受付"})
	dept := idOf(t, v)
	_, v = anyDo(admin, "GET", "/api/admin/posts?departmentId="+strconv.Itoa(dept), nil)
	post := idOf(t, v.([]any)[0])

	gen := func(extra map[string]any) (int, any) {
		body := map[string]any{
			"postId":      post,
			"windows":     []map[string]string{{"startsAt": "2026-11-01T09:00:00+09:00", "endsAt": "2026-11-01T10:00:00+09:00"}},
			"slotMinutes": 30, "minPeople": 1, "maxPeople": 2,
		}
		for k, x := range extra {
			body[k] = x
		}
		return anyDo(admin, "POST", "/api/admin/slots/generate", body)
	}
	code, v := gen(nil)
	if code != http.StatusCreated || len(v.([]any)) != 2 {
		t.Fatalf("generate = %d %v", code, v)
	}
	s1, s2 := idOf(t, v.([]any)[0]), idOf(t, v.([]any)[1])
	if m := asMap(t, v.([]any)[0]); m["departmentId"] != float64(dept) || m["postId"] != float64(post) || m["maxPeople"] != float64(2) {
		t.Errorf("slot shape = %v", m)
	}
	if code, v := gen(nil); code != http.StatusConflict || errCode(v) != "overlap" {
		t.Errorf("generate over existing = %d %v", code, v)
	}
	if code, v := gen(map[string]any{"postId": 999999}); code != http.StatusBadRequest || errCode(v) != "unknown_post" {
		t.Errorf("generate unknown post = %d %v", code, v)
	}
	if code, v := gen(map[string]any{"postId": nil}); code != http.StatusBadRequest || errCode(v) != "unknown_post" {
		t.Errorf("generate without post = %d %v", code, v)
	}
	if code, v := gen(map[string]any{"slotMinutes": 7}); code != http.StatusBadRequest || errCode(v) != "invalid" {
		t.Errorf("generate 7 minutes = %d %v", code, v)
	}
	if code, v := gen(map[string]any{"windows": []map[string]string{{"startsAt": "2026-01-01T00:00:00+09:00", "endsAt": "2126-01-01T00:00:00+09:00"}}}); code != http.StatusUnprocessableEntity || errCode(v) != "too_many_slots" {
		t.Errorf("generate too many = %d %v", code, v)
	}
	// 持ち場の複製: 日数をずらして作る。同じ日に重なると 409、枠がなければ 404
	code, v = anyDo(admin, "POST", "/api/admin/slots/copy", map[string]any{"slotIds": []int{s1}, "shiftDays": []int{1}})
	if code != http.StatusCreated || len(v.([]any)) != 1 {
		t.Fatalf("copy = %d %v", code, v)
	}
	copied := idOf(t, v.([]any)[0])
	if code, v := anyDo(admin, "POST", "/api/admin/slots/copy", map[string]any{"slotIds": []int{s1}, "shiftDays": []int{1}}); code != http.StatusConflict || errCode(v) != "overlap" {
		t.Errorf("copy over existing = %d %v", code, v)
	}
	if code, v := anyDo(admin, "POST", "/api/admin/slots/copy", map[string]any{"slotIds": []int{999999}, "shiftDays": []int{2}}); code != http.StatusNotFound || errCode(v) != "not_found" {
		t.Errorf("copy missing = %d %v", code, v)
	}
	if code, v := anyDo(admin, "POST", "/api/admin/slots/copy", map[string]any{"slotIds": []int{s1}, "shiftDays": []int{0}}); code != http.StatusBadRequest || errCode(v) != "invalid" {
		t.Errorf("copy by zero days = %d %v", code, v)
	}
	// 一覧（部門で絞る。正の整数でなければ 400）
	if code, v := anyDo(admin, "GET", "/api/admin/slots?departmentId="+strconv.Itoa(dept), nil); code != http.StatusOK || len(v.([]any)) != 3 {
		t.Errorf("list slots = %d %v", code, v)
	}
	for _, q := range []string{"abc", "0", "-1", "1.5"} {
		if code, v := anyDo(admin, "GET", "/api/admin/slots?departmentId="+q, nil); code != http.StatusBadRequest || errCode(v) != "bad_request" {
			t.Errorf("list slots %s = %d %v", q, code, v)
		}
	}
	// 変更: 別の枠と重なれば 409。存在しなければ 404。時間を変えられる
	if code, v := anyDo(admin, "PUT", "/api/admin/slots/"+strconv.Itoa(s1), map[string]any{"startsAt": "2026-11-01T09:20:00+09:00", "endsAt": "2026-11-01T09:50:00+09:00", "minPeople": 1, "maxPeople": 3}); code != http.StatusConflict || errCode(v) != "overlap" {
		t.Errorf("update into another slot = %d %v", code, v)
	}
	if code, v := anyDo(admin, "PUT", "/api/admin/slots/"+strconv.Itoa(s1), map[string]any{"startsAt": "2026-11-01T08:00:00+09:00", "endsAt": "2026-11-01T08:30:00+09:00", "minPeople": 1, "maxPeople": 3}); code != http.StatusOK || asMap(t, v)["maxPeople"] != float64(3) {
		t.Errorf("update slot = %d %v", code, v)
	}
	if code, _ := anyDo(admin, "PUT", "/api/admin/slots/999999", map[string]any{"startsAt": "2026-11-01T08:00:00+09:00", "endsAt": "2026-11-01T08:30:00+09:00", "minPeople": 1, "maxPeople": 3}); code != http.StatusNotFound {
		t.Errorf("update missing slot = %d, want 404", code)
	}
	if code, _ := anyDo(admin, "PUT", "/api/admin/slots/"+strconv.Itoa(s1), map[string]any{"startsAt": "2026-11-01T08:00:00+09:00"}); code != http.StatusBadRequest {
		t.Errorf("update with missing fields = %d, want 400", code)
	}

	// 本人のシフト: 公開版だけ見える。公開日時は settings から
	exec(`INSERT INTO published_shifts (user_id, slot_id, department_id, post_id, post_name, starts_at, ends_at)
SELECT 8002, id, department_id, post_id, '前の名前', starts_at, ends_at FROM shift_slots WHERE id = $1`, copied)
	exec(`INSERT INTO assignments (user_id, slot_id, source, status) VALUES (8002, $1, 'auto', 'draft')`, s2)
	code, v = anyDo(member, "GET", "/api/app/shifts", nil)
	if code != http.StatusOK {
		t.Fatalf("my shifts = %d %v", code, v)
	}
	shifts := asMap(t, v)["shifts"].([]any)
	if len(shifts) != 1 || asMap(t, shifts[0])["slotId"] != float64(copied) || asMap(t, shifts[0])["department"] != "受付" || asMap(t, shifts[0])["post"] != "全体" {
		t.Errorf("my shifts = %v", shifts)
	}
	if asMap(t, v)["publishedAt"] != nil {
		t.Errorf("publishedAt before publish = %v", asMap(t, v)["publishedAt"])
	}
	// 公開後の変更: 本人のものだけ見え、確認すると消える。ほかの人の変更は確認できない
	exec(`INSERT INTO shift_changes (id, user_id, slot_id, department_id, before, after) VALUES
(901, 8002, 1, $1, NULL, '{"postId":1,"post":"受付","startsAt":"2026-11-01T00:00:00.000Z","endsAt":"2026-11-01T01:00:00.000Z"}'),
(902, 8001, 1, $1, '{"postId":1,"post":"受付","startsAt":"2026-11-01T00:00:00.000Z","endsAt":"2026-11-01T01:00:00.000Z"}', NULL)`, dept)
	changes := func(c *client) []any {
		_, v := anyDo(c, "GET", "/api/app/shifts", nil)
		return asMap(t, v)["changes"].([]any)
	}
	if got := changes(member); len(got) != 1 || asMap(t, got[0])["before"] != nil || asMap(t, asMap(t, got[0])["after"])["startsAt"] != "2026-11-01T00:00:00Z" {
		t.Errorf("changes = %v", got)
	}
	if code, _ := anyDo(member, "POST", "/api/v1/shifts/changes/ack", map[string]any{"ids": []int{}}); code != http.StatusBadRequest {
		t.Errorf("ack empty = %d, want 400", code)
	}
	if code, _ := anyDo(member, "POST", "/api/v1/shifts/changes/ack", map[string]any{"ids": []int{901, 902}}); code != http.StatusNoContent {
		t.Errorf("ack = %d, want 204", code)
	}
	if got := changes(member); len(got) != 0 {
		t.Errorf("changes after ack = %v", got)
	}
	if got := changes(admin); len(got) != 1 {
		t.Errorf("other's changes after ack = %v", got)
	}
	exec(`INSERT INTO settings (key, value) VALUES ('shifts_published_at', '"2026-11-01T00:00:00Z"'::jsonb)`)
	if _, v := anyDo(member, "GET", "/api/app/shifts", nil); asMap(t, v)["publishedAt"] != "2026-11-01T00:00:00Z" {
		t.Errorf("publishedAt = %v", asMap(t, v)["publishedAt"])
	}

	// 1 件の削除（割り当ても一緒に消える）・数字でない ID は 404
	if code, v := anyDo(admin, "DELETE", "/api/admin/slots/"+strconv.Itoa(copied), nil); code != http.StatusOK || asMap(t, v)["ok"] != true {
		t.Errorf("delete slot = %d %v", code, v)
	}
	if code, _ := anyDo(admin, "DELETE", "/api/admin/slots/"+strconv.Itoa(copied), nil); code != http.StatusNotFound {
		t.Errorf("delete missing slot = %d, want 404", code)
	}
	if code, _ := anyDo(admin, "DELETE", "/api/admin/slots/abc", nil); code != http.StatusNotFound {
		t.Errorf("delete non-numeric slot = %d, want 404", code)
	}
	// 持ち場は枠がある間は消せない（409 has_slots）
	if code, v := anyDo(admin, "DELETE", "/api/admin/posts/"+strconv.Itoa(post), nil); code != http.StatusConflict || errCode(v) != "has_slots" {
		t.Errorf("delete post with slots = %d %v", code, v)
	}
	// 部門の枠を一括で消す（dept は正の整数）
	for _, q := range []string{"abc", "0", "1.2", ""} {
		if code, v := anyDo(admin, "DELETE", "/api/admin/slots?dept="+q, nil); code != http.StatusBadRequest || errCode(v) != "bad_request" {
			t.Errorf("bulk delete dept=%q = %d %v", q, code, v)
		}
	}
	if code, v := anyDo(admin, "DELETE", "/api/admin/slots?dept="+strconv.Itoa(dept), nil); code != http.StatusOK || asMap(t, v)["deleted"] != float64(2) {
		t.Errorf("bulk delete = %d %v", code, v)
	}
	// 枠を消しても、次に公開するまで本人の画面は変わらない
	if _, v := anyDo(member, "GET", "/api/app/shifts", nil); len(asMap(t, v)["shifts"].([]any)) != 1 {
		t.Errorf("shifts after bulk delete = %v", v)
	}
	if code, v := anyDo(admin, "DELETE", "/api/admin/posts/"+strconv.Itoa(post), nil); code != http.StatusOK || asMap(t, v)["ok"] != true {
		t.Errorf("delete post = %d %v", code, v)
	}
}
