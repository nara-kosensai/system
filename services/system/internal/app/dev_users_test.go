package app_test

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// GET /auth/dev-users は、今ログインできる人だけを、管理者・名前の順で返す。labels は今の年度の役割。
func TestDevUsersHTTP(t *testing.T) {
	// 行レベルセキュリティを効かせる（ログインの前なので、団体の所属はそのままでは見えない）
	srv, pool := goAuthServerSrv(t, false, map[string]string{"DB_APP_ROLE": "hr_app"})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('rep@example.test', '代表者', now() - interval '1 hour')`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('mem@example.test', '構成員', now() - interval '1 hour')`)
	exec(`INSERT INTO users (email, name) VALUES ('inactive@example.test', '未有効化')`)
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES (gen_random_uuid(), 9401, '今年度', true)`)
	exec(`INSERT INTO organization (id, name, kind) VALUES ('11111111-1111-1111-1111-111111111111', 'たこ焼き', 'club')`)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name)
		SELECT '22222222-2222-2222-2222-222222222222', '11111111-1111-1111-1111-111111111111', id, 'shop', '店' FROM fiscal_year WHERE is_current`)
	exec(`INSERT INTO membership (id, participation_id, person_id, role)
		SELECT gen_random_uuid(), '22222222-2222-2222-2222-222222222222', id, 'representative' FROM person WHERE email = 'rep@example.test'`)
	exec(`INSERT INTO membership (id, participation_id, person_id, role)
		SELECT gen_random_uuid(), '22222222-2222-2222-2222-222222222222', id, 'member' FROM person WHERE email = 'mem@example.test'`)

	c := newClient(t, ts)
	r := wsCall(t, c, "GET", "/api/v1/auth/dev-users", nil, nil)
	if r.status != 200 {
		t.Fatalf("dev-users: %d %s", r.status, r.body)
	}
	rows := wsRows(t, r)
	if len(rows) != 3 {
		t.Fatalf("人の数 %d（期待 3: 管理者・代表者・構成員。未有効化は出さない）: %s", len(rows), r.body)
	}
	if rows[0]["email"] != "admin@example.test" || rows[0]["isAdmin"] != true {
		t.Fatalf("管理者が先でない: %s", r.body)
	}
	if rows[1]["name"] != "代表者" || rows[2]["name"] != "構成員" {
		t.Fatalf("名前の順でない: %s", r.body)
	}
	labels, _ := rows[1]["labels"].([]any)
	if len(labels) != 1 || labels[0] != "たこ焼き 代表者" {
		t.Fatalf("labels: %v", rows[1]["labels"])
	}
	if !strings.Contains(string(r.body), `"labels":[]`) {
		t.Fatalf("役割のない人は空の配列にする: %s", r.body)
	}
}

// 開発用ログインが無効なら、一覧も存在しない（404）。
func TestDevUsersDisabled(t *testing.T) {
	srv, _ := goAuthServerSrv(t, false, map[string]string{"AUTH_DEV_LOGIN": "false"})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	r := wsCall(t, newClient(t, ts), "GET", "/api/v1/auth/dev-users", nil, nil)
	if r.status != 404 {
		t.Fatalf("開発用ログインが無効なのに一覧が出た: %d %s", r.status, r.body)
	}
}
