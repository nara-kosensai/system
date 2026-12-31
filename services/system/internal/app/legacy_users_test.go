package app_test

import (
	"context"
	"net/http"
	"testing"
)

// 旧 Hono の利用者（admin の users.ts・store.ts）・有効化（activation）・操作履歴（assign の audit）・
// 1 件の枠の作成・本人の情報と初回確認（index.ts の /api/me）が、Go で同じ応答を返すことを確かめる。
// 管理者の旧 ID は 8001 からの固定値。first_login_confirmed_at を入れた管理者だけが、管理者の API を使える。

// seedUsersAdmins は確認が済んだ管理者と、確認が済んでいない管理者、部員を入れる。
func seedUsersAdmins(exec func(sql string, args ...any)) {
	exec(`INSERT INTO departments (id, name) VALUES (1, '総務部'), (2, '模擬店部')`)
	exec(`INSERT INTO users (id, email, name, is_admin, activated_at, first_login_confirmed_at) VALUES (8001, 'admin@example.test', '管理者', true, now() - interval '1 hour', now() - interval '1 hour')`)
	exec(`INSERT INTO users (id, email, name, is_admin, activated_at) VALUES (8004, 'newadmin@example.test', '未確認の管理者', true, now() - interval '1 hour')`)
	exec(`INSERT INTO users (id, email, name, activated_at, first_login_confirmed_at) VALUES (8002, 'member@example.test', '部員', now() - interval '1 hour', now() - interval '1 hour')`)
	exec(`INSERT INTO users (id, email, name, activated_at, first_login_confirmed_at) VALUES (8003, 'other@example.test', '他の部員', now() - interval '1 hour', now() - interval '1 hour')`)
}

// TestLegacyUsersAccessInGo は利用者・有効化・操作履歴・枠の作成の権限（401・403・初回確認の 403）を確かめる。
func TestLegacyUsersAccessInGo(t *testing.T) {
	ts, exec := goAuthServer(t)
	seedUsersAdmins(exec)
	routes := []struct{ method, path string }{
		{"GET", "/api/admin/users"}, {"POST", "/api/admin/users"}, {"POST", "/api/admin/users/import"},
		{"PUT", "/api/admin/users/8002"}, {"DELETE", "/api/admin/users/8002"}, {"DELETE", "/api/admin/users/8002/identity"},
		{"GET", "/api/admin/activation"}, {"PUT", "/api/admin/activation"}, {"GET", "/api/admin/audit"},
		{"POST", "/api/admin/slots"},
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
	// 管理者でも、初回確認が済んでいなければ onboarding_required（旧 Hono の requireConfirmed）
	unconfirmed := newClient(t, ts)
	unconfirmed.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "newadmin@example.test"})
	if code, v := anyDo(unconfirmed, "GET", "/api/admin/users", nil); code != http.StatusForbidden || errCode(v) != "onboarding_required" {
		t.Errorf("unconfirmed admin users = %d %v", code, v)
	}
}

// TestLegacyMeInGo は /api/me・初回確認の応答の形と、確認の前後の値を確かめる。
func TestLegacyMeInGo(t *testing.T) {
	ts, exec := goAuthServer(t)
	seedUsersAdmins(exec)
	anon := newClient(t, ts)
	for _, p := range []string{"/api/me", "/api/me/onboarding"} {
		if code, _ := anyDo(anon, "GET", p, nil); code != http.StatusUnauthorized {
			t.Errorf("anon %s = %d, want 401", p, code)
		}
	}
	if code, _ := anyDo(anon, "POST", "/api/me/onboarding/confirm", map[string]any{}); code != http.StatusUnauthorized {
		t.Errorf("anon confirm = %d, want 401", code)
	}

	admin := newClient(t, ts)
	admin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "admin@example.test"})
	code, v := anyDo(admin, "GET", "/api/me", nil)
	m := asMap(t, v)
	if code != http.StatusOK || m["email"] != "admin@example.test" || m["name"] != "管理者" || m["isAdmin"] != true || m["confirmed"] != true || m["id"] != float64(8001) {
		t.Errorf("admin me = %d %v", code, m)
	}

	// 旧 users の行がない人は、ログインできても 401
	nolegacy := newClient(t, ts)
	nolegacy.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "stranger@example.test"})
	if code, _ := anyDo(nolegacy, "GET", "/api/me", nil); code != http.StatusUnauthorized {
		t.Errorf("no legacy row me = %d, want 401", code)
	}

	// 初回確認の前は confirmed=false。確認のあとは true
	newAdmin := newClient(t, ts)
	newAdmin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "newadmin@example.test"})
	if code, v := anyDo(newAdmin, "GET", "/api/me", nil); code != http.StatusOK || asMap(t, v)["confirmed"] != false {
		t.Errorf("unconfirmed me = %d %v", code, v)
	}
	if code, v := anyDo(newAdmin, "GET", "/api/me/onboarding", nil); code != http.StatusOK || asMap(t, v)["confirmed"] != false {
		t.Errorf("onboarding before = %d %v", code, v)
	}
	if code, v := anyDo(newAdmin, "POST", "/api/me/onboarding/confirm", map[string]any{}); code != http.StatusOK || asMap(t, v)["confirmed"] != true {
		t.Errorf("confirm = %d %v", code, v)
	}
	if code, v := anyDo(newAdmin, "GET", "/api/me", nil); code != http.StatusOK || asMap(t, v)["confirmed"] != true {
		t.Errorf("confirmed me = %d %v", code, v)
	}
}

// TestLegacyUsersCRUDInGo は利用者の作成・変更・削除の検査（順と code）を確かめる。
func TestLegacyUsersCRUDInGo(t *testing.T) {
	ts, exec := goAuthServer(t)
	seedUsersAdmins(exec)
	admin := newClient(t, ts)
	admin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "admin@example.test"})

	body := func(email string) map[string]any {
		return map[string]any{"email": email, "name": "新しい人", "isAdmin": false, "targetMinutes": nil, "maxMinutes": nil,
			"roles": []any{map[string]any{"departmentId": 1, "requiresAvailability": false, "kind": "general", "position": nil, "unitId": nil}}}
	}
	code, v := anyDo(admin, "POST", "/api/admin/users", body("new@example.test"))
	if code != http.StatusCreated {
		t.Fatalf("create = %d %v", code, v)
	}
	newID := idOf(t, v)
	if errCode(v) != "" {
		t.Fatalf("create error code: %v", v)
	}
	if code, v := anyDo(admin, "POST", "/api/admin/users", body("new@example.test")); code != http.StatusConflict || errCode(v) != "email_taken" {
		t.Errorf("dup email = %d %v", code, v)
	}
	bad := body("bad@example.test")
	bad["roles"] = []any{map[string]any{"departmentId": 1, "requiresAvailability": false, "kind": "general", "position": nil, "unitId": 999999}}
	if code, v := anyDo(admin, "POST", "/api/admin/users", bad); code != http.StatusBadRequest || errCode(v) != "unknown_unit" {
		t.Errorf("unknown unit = %d %v", code, v)
	}
	// 自分の管理者をやめることと、自分を消すことは、いずれも 400
	self := map[string]any{"email": "admin@example.test", "name": "管理者", "isAdmin": false, "roles": []any{}}
	if code, v := anyDo(admin, "PUT", "/api/admin/users/8001", self); code != http.StatusBadRequest || errCode(v) != "cannot_demote_self" {
		t.Errorf("self demote = %d %v", code, v)
	}
	if code, v := anyDo(admin, "DELETE", "/api/admin/users/8001", nil); code != http.StatusBadRequest || errCode(v) != "cannot_delete_self" {
		t.Errorf("self delete = %d %v", code, v)
	}
	if code, v := anyDo(admin, "PUT", "/api/admin/users/999999", body("ghost@example.test")); code != http.StatusNotFound || errCode(v) != "not_found" {
		t.Errorf("unknown put = %d %v", code, v)
	}
	if code, v := anyDo(admin, "DELETE", "/api/admin/users/abc", nil); code != http.StatusNotFound || errCode(v) != "not_found" {
		t.Errorf("non numeric delete = %d %v", code, v)
	}
	if code, v := anyDo(admin, "PUT", "/api/admin/users/"+itoa(newID), body("other@example.test")); code != http.StatusConflict || errCode(v) != "email_taken" {
		t.Errorf("put email taken = %d %v", code, v)
	}
	if code, v := anyDo(admin, "DELETE", "/api/admin/users/"+itoa(newID), nil); code != http.StatusOK || asMap(t, v)["ok"] != true {
		t.Errorf("delete = %d %v", code, v)
	}
	if code, v := anyDo(admin, "GET", "/api/admin/users", nil); code != http.StatusOK {
		t.Errorf("list = %d %v", code, v)
	} else {
		for _, u := range asList(t, v) {
			if u.(map[string]any)["email"] == "new@example.test" {
				t.Errorf("deleted user still listed")
			}
		}
	}
}

// TestUserGroupsInGo は、ユーザーの画面で執行部・放送部の所属を付け、変え、外せることを確かめる。
// groups を送らない更新では所属を変えない。
func TestUserGroupsInGo(t *testing.T) {
	ts, exec := goAuthServer(t)
	seedUsersAdmins(exec)
	admin := newClient(t, ts)
	admin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "admin@example.test"})
	const path = "/api/admin/users/8002"
	body := func(groups any) map[string]any {
		b := map[string]any{"email": "member@example.test", "name": "部員", "isAdmin": false, "targetMinutes": nil, "maxMinutes": nil, "roles": []any{}}
		if groups != nil {
			b["groups"] = groups
		}
		return b
	}
	group := func(code, title string) map[string]any { return map[string]any{"code": code, "title": title} }
	// 一覧に出る所属を「code:役職」で返す
	listed := func() string {
		t.Helper()
		_, v := anyDo(admin, "GET", "/api/admin/users", nil)
		for _, u := range asList(t, v) {
			if m := asMap(t, u); m["id"] == float64(8002) {
				out := ""
				for _, g := range asList(t, m["groups"]) {
					out += asMap(t, g)["code"].(string) + ":" + asMap(t, g)["title"].(string) + " "
				}
				return out
			}
		}
		t.Fatal("user 8002 not listed")
		return ""
	}
	for _, c := range []struct {
		name   string
		groups any
		want   string
	}{
		{"両方に付ける（役職が空なら一般）", []any{group("executive", "書記"), group("broadcast", " ")}, "broadcast:一般 executive:書記 "},
		{"送らなければ変えない", nil, "broadcast:一般 executive:書記 "},
		{"役職を変え、片方を外す", []any{group("executive", "会長")}, "executive:会長 "},
		{"全部外す", []any{}, ""},
	} {
		if code, v := anyDo(admin, "PUT", path, body(c.groups)); code != http.StatusOK {
			t.Fatalf("%s: %d %v", c.name, code, v)
		}
		if got := listed(); got != c.want {
			t.Errorf("%s: groups = %q, want %q", c.name, got, c.want)
		}
	}
	// 高実は部門の所属で決まるので付けられない。同じ所属を二つ送るのも誤り
	for _, bad := range [][]any{{group("committee", "一般")}, {group("executive", "a"), group("executive", "b")}} {
		if code, _ := anyDo(admin, "PUT", path, body(bad)); code != http.StatusBadRequest {
			t.Errorf("bad groups %v = %d, want 400", bad, code)
		}
	}
}

// TestLegacyUsersImportInGo は CSV の取込（行番号つきの 422・確認だけの dryRun・全部か無しか）を確かめる。
func TestLegacyUsersImportInGo(t *testing.T) {
	ts, exec := goAuthServer(t)
	seedUsersAdmins(exec)
	admin := newClient(t, ts)
	admin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "admin@example.test"})

	header := "email,name,isAdmin,targetMinutes,maxMinutes,dept1,dept2\n"
	good := header + "csv1@example.test,取込 一,false,,,,\ncsv2@example.test,取込 二,false,,,,\n"
	bad := header + "csv1@example.test,取込 一,false,,,,\nnot-an-email,誤り,false,,,,\n"

	if code, v := anyDo(admin, "POST", "/api/admin/users/import", map[string]any{"csv": bad}); code != http.StatusUnprocessableEntity {
		t.Errorf("bad csv = %d %v", code, v)
	} else if errs := asList(t, asMap(t, v)["errors"]); len(errs) == 0 {
		t.Errorf("bad csv has no errors: %v", v)
	}
	if code, v := anyDo(admin, "POST", "/api/admin/users/import", map[string]any{"csv": good, "dryRun": true}); code != http.StatusOK || asMap(t, v)["valid"] != float64(2) {
		t.Errorf("dry run = %d %v", code, v)
	}
	// dryRun では登録されていない
	if code, v := anyDo(admin, "GET", "/api/admin/users", nil); code == http.StatusOK {
		for _, u := range asList(t, v) {
			if u.(map[string]any)["email"] == "csv1@example.test" {
				t.Errorf("dry run registered a user")
			}
		}
	}
	if code, v := anyDo(admin, "POST", "/api/admin/users/import", map[string]any{"csv": good}); code != http.StatusOK || asMap(t, v)["created"] != float64(2) {
		t.Errorf("import = %d %v", code, v)
	}
	// 自分の管理者を外す行があれば、1 行でも全部取り込まない
	self := header + "admin@example.test,管理者,false,,,,\n"
	if code, v := anyDo(admin, "POST", "/api/admin/users/import", map[string]any{"csv": self}); code != http.StatusBadRequest || errCode(v) != "cannot_demote_self" {
		t.Errorf("import self demote = %d %v", code, v)
	}
}

// TestLegacyActivationInGo は有効化の取得・設定と、有効でなくなった人のセッションの失効を確かめる。
func TestLegacyActivationInGo(t *testing.T) {
	ts, exec := goAuthServer(t)
	seedUsersAdmins(exec)
	admin := newClient(t, ts)
	admin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "admin@example.test"})
	member := newClient(t, ts)
	member.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "member@example.test"})
	if code, _ := anyDo(member, "GET", "/api/me", nil); code != http.StatusOK {
		t.Fatalf("member before = %d", code)
	}

	if code, v := anyDo(admin, "GET", "/api/admin/activation", nil); code != http.StatusOK {
		t.Errorf("get activation = %d %v", code, v)
	} else if m := asMap(t, v); m["now"] == nil || m["departments"] == nil || m["users"] == nil {
		t.Errorf("activation shape = %v", m)
	}
	if code, v := anyDo(admin, "PUT", "/api/admin/activation", map[string]any{"target": "people", "ids": []int{8002}, "mode": "now"}); code != http.StatusBadRequest || errCode(v) != "invalid" {
		t.Errorf("bad target = %d %v", code, v)
	}
	if code, v := anyDo(admin, "PUT", "/api/admin/activation", map[string]any{"target": "users", "ids": []int{999999}, "mode": "now"}); code != http.StatusNotFound || errCode(v) != "not_found" {
		t.Errorf("unknown id = %d %v", code, v)
	}
	// 部門の単位の有効化はやめた
	if code, v := anyDo(admin, "PUT", "/api/admin/activation", map[string]any{"target": "departments", "ids": []int{1}, "mode": "now"}); code != http.StatusBadRequest || errCode(v) != "invalid" {
		t.Errorf("departments target = %d %v", code, v)
	}
	// 登録した人は、最初から有効（1人ずつの登録も CSV も）
	if code, v := anyDo(admin, "POST", "/api/admin/users", map[string]any{"email": "fresh@example.test", "name": "新人", "isAdmin": false, "targetMinutes": nil, "maxMinutes": nil, "roles": []any{}}); code >= 300 {
		t.Fatalf("create = %d %v", code, v)
	}
	if code, v := anyDo(admin, "POST", "/api/admin/users/import", map[string]any{"csv": "email,name\nfresh2@example.test,新人2\n"}); code != http.StatusOK {
		t.Fatalf("import = %d %v", code, v)
	}
	for _, email := range []string{"fresh@example.test", "fresh2@example.test"} {
		c := newClient(t, ts)
		c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": email})
		if code, v := anyDo(c, "GET", "/api/me", nil); code != http.StatusOK {
			t.Errorf("%s me = %d %v, want 200", email, code, v)
		}
	}
	// 停止すると、その人のセッションは次の要求から 401 になる
	if code, v := anyDo(admin, "PUT", "/api/admin/activation", map[string]any{"target": "users", "ids": []int{8002}, "mode": "off"}); code != http.StatusOK || asMap(t, v)["updated"] != float64(1) {
		t.Errorf("off = %d %v", code, v)
	}
	if code, _ := anyDo(member, "GET", "/api/me", nil); code != http.StatusUnauthorized {
		t.Errorf("member after off = %d, want 401", code)
	}
}

// TestLegacyAuditAndSlotAndIdentityInGo は操作履歴の形・枠の検査・本人確認の固定の解除（404）を確かめる。
func TestLegacyAuditAndSlotAndIdentityInGo(t *testing.T) {
	ts, exec := goAuthServer(t)
	seedUsersAdmins(exec)
	admin := newClient(t, ts)
	admin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "admin@example.test"})

	if code, v := anyDo(admin, "GET", "/api/admin/audit?limit=0", nil); code != http.StatusBadRequest || errCode(v) != "invalid" {
		t.Errorf("audit limit 0 = %d %v", code, v)
	}
	if code, v := anyDo(admin, "GET", "/api/admin/audit?limit=5", nil); code != http.StatusOK {
		t.Errorf("audit = %d %v", code, v)
	} else if len(asList(t, v)) > 5 {
		t.Errorf("audit over limit: %v", v)
	}
	// 枠の作成: 5 分の倍数でない時刻は 400、持ち場がなければ unknown_post
	slot := map[string]any{"postId": 999999, "startsAt": "2030-01-01T10:02:00Z", "endsAt": "2030-01-01T11:00:00Z", "minPeople": 1, "maxPeople": 2}
	if code, v := anyDo(admin, "POST", "/api/admin/slots", slot); code != http.StatusBadRequest || errCode(v) != "invalid" {
		t.Errorf("slot not 5 minutes = %d %v", code, v)
	}
	slot["startsAt"] = "2030-01-01T10:00:00Z"
	if code, v := anyDo(admin, "POST", "/api/admin/slots", slot); code != http.StatusBadRequest || errCode(v) != "unknown_post" {
		t.Errorf("unknown post = %d %v", code, v)
	}
	// 本人確認の固定がない人の解除は 404
	if code, v := anyDo(admin, "DELETE", "/api/admin/users/8002/identity", nil); code != http.StatusNotFound || errCode(v) != "not_found" {
		t.Errorf("identity none = %d %v", code, v)
	}
	if code, v := anyDo(admin, "DELETE", "/api/admin/users/abc/identity", nil); code != http.StatusNotFound || errCode(v) != "not_found" {
		t.Errorf("identity non numeric = %d %v", code, v)
	}
}

// TestLegacyUsersTriggerEffectsInGo は、Go が書いた行で DB のトリガーが働くことを確かめる
// （役職の変更で buddycom の権限の通知が出る・管理者を外すとその人のセッションが失効する）。Go は同じ表に二重に書かない。
func TestLegacyUsersTriggerEffectsInGo(t *testing.T) {
	ts, exec, pool := goAuthServerOpts(t, false)
	seedUsersAdmins(exec)
	// 今の年度があると、旧の所属が新しい台帳（staff_assignment）に写り、buddycom の権限の通知が出る
	exec(`INSERT INTO fiscal_year (id, number, name, status) VALUES (gen_random_uuid(), 1, '第1回', 'session')`)
	exec(`UPDATE fiscal_year SET is_current = true WHERE number = 1`)
	admin := newClient(t, ts)
	admin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "admin@example.test"})

	var before int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox_events WHERE topic = 'buddycom.entitlements.changed'`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	role := map[string]any{"email": "member@example.test", "name": "部員", "isAdmin": false, "targetMinutes": nil, "maxMinutes": nil,
		"roles": []any{map[string]any{"departmentId": 2, "requiresAvailability": true, "kind": "general", "position": nil, "unitId": nil}}}
	if code, v := anyDo(admin, "PUT", "/api/admin/users/8002", role); code != http.StatusOK {
		t.Fatalf("role change = %d %v", code, v)
	}
	var after int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox_events WHERE topic = 'buddycom.entitlements.changed'`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after <= before {
		t.Errorf("role change wrote no buddycom.entitlements.changed event (before %d, after %d)", before, after)
	}
	var personRoles int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM staff_assignment sa JOIN person p ON p.id = sa.person_id WHERE p.legacy_id = 8002`).Scan(&personRoles); err != nil {
		t.Fatal(err)
	}
	if personRoles == 0 {
		t.Errorf("role change did not reach staff_assignment through the sync trigger")
	}

	// 管理者を外すと、その人のセッションは失効する（users_sync_person の権限の変更）
	revoked := newClient(t, ts)
	revoked.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "newadmin@example.test"})
	if code, _ := anyDo(revoked, "GET", "/api/me", nil); code != http.StatusOK {
		t.Fatalf("newadmin before = %d", code)
	}
	demote := map[string]any{"email": "newadmin@example.test", "name": "未確認の管理者", "isAdmin": false, "roles": []any{}}
	if code, v := anyDo(admin, "PUT", "/api/admin/users/8004", demote); code != http.StatusOK {
		t.Fatalf("demote = %d %v", code, v)
	}
	if code, _ := anyDo(revoked, "GET", "/api/me", nil); code != http.StatusUnauthorized {
		t.Errorf("demoted admin session = %d, want 401", code)
	}
}

// TestLegacyRoleRemovalEndsSession は、部門だけで有効だった人を部門から外すと、ログインが切れることを確かめる。
func TestLegacyRoleRemovalEndsSession(t *testing.T) {
	ts, exec := goAuthServer(t)
	seedUsersAdmins(exec)
	exec(`INSERT INTO departments (id, name, activated_at) VALUES (8501, '有効な部門', now() - interval '1 day')`)
	exec(`INSERT INTO users (id, email, name, first_login_confirmed_at) VALUES (8502, 'viadept@example.test', '部門で有効', now()), (8503, 'viacsv@example.test', '部門で有効（CSV）', now())`)
	exec(`INSERT INTO user_roles (user_id, department_id) VALUES (8502, 8501), (8503, 8501)`)
	login := func(email string) *client {
		c := newClient(t, ts)
		c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": email})
		return c
	}
	admin, edited, imported := login("admin@example.test"), login("viadept@example.test"), login("viacsv@example.test")
	for _, c := range []*client{edited, imported} {
		if code, _ := anyDo(c, "GET", "/api/me", nil); code != http.StatusOK {
			t.Fatalf("before = %d", code)
		}
	}
	if code, v := anyDo(admin, "PUT", "/api/admin/users/8502", map[string]any{"email": "viadept@example.test", "name": "部門で有効",
		"isAdmin": false, "roles": []any{}}); code != http.StatusOK {
		t.Fatalf("update = %d %v", code, v)
	}
	if code, v := anyDo(admin, "POST", "/api/admin/users/import", map[string]any{"csv": "email,name\nviacsv@example.test,部門で有効\n"}); code != http.StatusOK {
		t.Fatalf("import = %d %v", code, v)
	}
	// /api/v1/me は有効化を見ないので、401 ならセッションそのものが切れている
	for _, c := range []*client{edited, imported} {
		if code, _ := anyDo(c, "GET", "/api/v1/me", nil); code != http.StatusUnauthorized {
			t.Errorf("after losing the department = %d, want 401", code)
		}
	}
}
