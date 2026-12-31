package app_test

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// TestStagingAccessGuestHTTP は、KOS に登録のない人をメールで入れる（26-FR-08）を HTTP で通して確かめる。
func TestStagingAccessGuestHTTP(t *testing.T) {
	cf := &fakeAccess{group: map[string]any{"name": "KOS staging", "include": []any{}, "exclude": []any{}, "require": []any{}}}
	cfs := httptest.NewServer(cf)
	t.Cleanup(cfs.Close)
	srv, pool := goAuthServerSrv(t, false, map[string]string{"DB_APP_ROLE": "hr_app", "STAGING_ACCESS_GROUPS": "全ステージング=" + stagingGroup,
		"CLOUDFLARE_ACCOUNT_ID": stagingAccount, "CLOUDFLARE_ACCESS_TOKEN": "test-token", "CLOUDFLARE_API_URL": cfs.URL})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	count := func(sql string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('a@example.test', 'a', now() - interval '1 hour')`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('susp@example.test', 'susp', now() - interval '1 hour')`)
	exec(`UPDATE person SET status = 'suspended' WHERE email = 'susp@example.test'`)
	login := func(email string) *client {
		t.Helper()
		c := newClient(t, ts)
		if res, _ := c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": email}); res.StatusCode != 200 {
			t.Fatalf("dev-login %s: %d", email, res.StatusCode)
		}
		return c
	}
	admin, member := login("admin@example.test"), login("a@example.test")
	base := "/api/v1/staging-access/" + stagingGroup
	add := func(name, email string) wsReply {
		t.Helper()
		return wsCall(t, admin, "POST", base+"/guests", nil, map[string]any{"name": name, "email": email})
	}
	expect := func(want ...string) {
		t.Helper()
		if got := cf.emails(); !slices.Equal(got, want) {
			t.Fatalf("Cloudflare の一覧: %v（期待 %v）", got, want)
		}
	}

	if r := wsCall(t, member, "POST", base+"/guests", nil, map[string]any{"name": "外部", "email": "x@example.test"}); r.status != 403 {
		t.Fatalf("管理者でない人が外部の人を足せた: %d", r.status)
	}

	// 足す。メールは前後の空白を除いて小文字になり、Cloudflare に写る
	r := add("  外部 太郎 ", "  Guest@Example.TEST ")
	if r.status != 200 {
		t.Fatalf("外部の人を足す: %d %s", r.status, r.body)
	}
	var grp struct {
		Guests []struct {
			Name, Email string
			Active      bool
		} `json:"guests"`
	}
	if err := json.Unmarshal(r.body, &grp); err != nil {
		t.Fatal(err)
	}
	if len(grp.Guests) != 1 || grp.Guests[0].Email != "guest@example.test" || grp.Guests[0].Name != "外部 太郎" || !grp.Guests[0].Active {
		t.Fatalf("外部の人の一覧: %+v", grp.Guests)
	}
	expect("guest@example.test")

	// 同じメール（大文字小文字違い）をもう一度足しても、変わらず成功し、監査は増えない
	if r := add("別の名前", "GUEST@example.test"); r.status != 200 {
		t.Fatalf("同じメールの再追加: %d %s", r.status, r.body)
	}
	if n := count(`SELECT count(*)::int FROM audit_event WHERE action = 'staging_access.guest_add'`); n != 1 {
		t.Fatalf("追加の監査: %d 件（期待 1）", n)
	}

	// KOS の人のメールは、状態を問わず足せない（停止中の人を外部の人として入れ直せない）
	for _, email := range []string{"a@example.test", "A@EXAMPLE.TEST", "susp@example.test"} {
		if r := add("重複", email); r.status != 409 || !strings.Contains(string(r.body), "person-exists") {
			t.Errorf("KOS の人のメール %s: %d %s（期待 409 person-exists）", email, r.status, r.body)
		}
	}

	// 決まりに合わない名前とメール
	for _, c := range []struct{ name, email string }{
		{"", "x@example.test"},
		{strings.Repeat("名", 101), "x@example.test"},
		{"x", "x <x@example.test>"},
		{"x", "x@invalid"},
		{"x", "a\r\nb@example.test"},
		{"x", strings.Repeat("a", 250) + "@example.test"},
		{"x", ""},
	} {
		if r := add(c.name, c.email); r.status != 422 {
			t.Errorf("不正な入力 %q %q: %d %s（期待 422）", c.name, c.email, r.status, r.body)
		}
	}

	// KOS に登録のない人のメールを、あとから KOS に登録して停止すると、写さない（Active が偽）
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('later@example.test', 'later', now() - interval '1 hour')`)
	exec(`UPDATE person SET status = 'suspended' WHERE email = 'later@example.test'`)
	if r := add("あとから", "later@example.test"); r.status != 409 {
		t.Fatalf("登録済みのメールを外部として足せた: %d", r.status)
	}
	exec(`INSERT INTO staging_access_guest (id, group_id, email, name, added_at) VALUES (gen_random_uuid(), $1, 'later@example.test', 'あとから', now())`, stagingGroup)
	if r := wsCall(t, admin, "POST", base+"/sync", nil, nil); r.status != 200 {
		t.Fatalf("反映: %d %s", r.status, r.body)
	}
	expect("guest@example.test")

	// 外す。いない人を外しても誤りにしない
	var guestID string
	if err := pool.QueryRow(t.Context(), `SELECT id::text FROM staging_access_guest WHERE email = 'guest@example.test'`).Scan(&guestID); err != nil {
		t.Fatal(err)
	}
	if r := wsCall(t, admin, "DELETE", base+"/guests/"+guestID, nil, nil); r.status != 200 {
		t.Fatalf("外部の人を外す: %d %s", r.status, r.body)
	}
	if r := wsCall(t, admin, "DELETE", base+"/guests/"+guestID, nil, nil); r.status != 200 {
		t.Fatalf("いない外部の人を外す: %d", r.status)
	}
	expect("nobody@kos.invalid") // 誰もいないグループは、宛先のない一覧として写す（cloudflare の決まり）

	// 監査には、名前もメールも入らない
	if n := count(`SELECT count(*)::int FROM audit_event WHERE action = 'staging_access.guest_remove' AND resource_id = $1`, guestID); n != 1 {
		t.Errorf("外す の監査: %d 件", n)
	}
	if n := count(`SELECT count(*)::int FROM audit_event WHERE action LIKE 'staging_access.guest_%' AND (changes::text LIKE '%guest@example.test%' OR changes::text LIKE '%外部%' OR changes::text LIKE '%later%')`); n != 0 {
		t.Errorf("監査に名前かメールが入っている: %d 件", n)
	}

	// 500人は、KOS の人と外部の人の合計で数える
	exec(`INSERT INTO staging_access_guest (id, group_id, email, name, added_at)
SELECT gen_random_uuid(), $1, 'bulk' || i || '@example.test', 'bulk', now() FROM generate_series(1, 500) i`, stagingGroup)
	if r := add("上限", "over@example.test"); r.status != 409 || !strings.Contains(string(r.body), "group-full") {
		t.Errorf("上限を超えた外部の人: %d %s（期待 409 group-full）", r.status, r.body)
	}
}
