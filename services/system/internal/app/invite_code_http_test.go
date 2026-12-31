package app_test

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/shortcode"
)

// ログイン中の人が招待コードで所属を足す（10-FR-77）。1人が入れる団体は、同じ年度の種類ごとに一つ（10-FR-40）。
// 模擬店の団体・展示の団体・放送部は、同時に所属できる。行レベルセキュリティの効く役割で確かめる。
func TestRedeemInviteCodeHTTP(t *testing.T) {
	srv, pool := goAuthServerSrv(t, false, map[string]string{"DB_APP_ROLE": "hr_app"})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('me@example.test', '本人', now() - interval '1 hour')`)
	fy := uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9401, '今年度', true)`, fy)
	n := 0
	// code は、参加（kind が空なら放送部）のコードを作る
	code := func(kind string) string {
		t.Helper()
		n++
		c := []string{"", "AAAAAAA2", "AAAAAAA3", "AAAAAAA4", "AAAAAAA5", "AAAAAAA6"}[n]
		var part, role, group, title any
		if kind == "" {
			group, title = "broadcast", "部員"
		} else {
			org, p := uuid.New(), uuid.New()
			exec(`INSERT INTO organization (id, name, kind) VALUES ($1, $2, 'club')`, org, "団体"+c)
			exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, $4, $5)`, p, org, fy, kind, "参加"+c)
			part, role = p, "member"
		}
		exec(`INSERT INTO invite_link (id, token_hash, affiliation, participation_id, role, license_group, license_title, created_by, expires_at)
SELECT gen_random_uuid(), $1, 'student', $2, $3, $4, $5, id, $6 FROM person WHERE email = 'admin@example.test'`,
			shortcode.Hash(c), part, role, group, title, time.Now().Add(time.Hour))
		return c
	}
	me := newClient(t, ts)
	me.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "me@example.test"})
	redeem := func(want int, c string) map[string]any {
		t.Helper()
		r := wsCall(t, me, "POST", "/api/v1/me/invite-code", nil, map[string]any{"code": c})
		if r.status != want {
			t.Fatalf("%s: %d（期待 %d） %s", c, r.status, want, r.body)
		}
		var m map[string]any
		_ = json.Unmarshal(r.body, &m)
		return m
	}
	// 所属が付くまで、組織図とマップの運営データは見えない（10-FR-78）
	see := func(want int) {
		t.Helper()
		for _, p := range []string{"/api/v1/org-chart", "/api/v1/map/ops"} {
			if r := wsCall(t, me, "GET", p, nil, nil); r.status != want {
				t.Fatalf("%s: %d（期待 %d） %s", p, r.status, want, r.body)
			}
		}
	}
	see(403)
	redeem(204, code("shop"))
	see(200)
	redeem(204, code("exhibit"))
	redeem(204, code(""))
	for _, kind := range []string{"shop", "exhibit"} {
		if m := redeem(409, code(kind)); m["rule"] != "one-organization-per-kind" {
			t.Fatalf("二つ目の %s: %v", kind, m)
		}
	}
	redeem(410, "ZZZZZZZZ")
	var members, roster, uses int
	if err := pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM membership m JOIN person p ON p.id = m.person_id WHERE p.email = 'me@example.test'),
(SELECT count(*) FROM license_group_member g JOIN person p ON p.id = g.person_id WHERE p.email = 'me@example.test'), (SELECT sum(uses) FROM invite_link)`).Scan(&members, &roster, &uses); err != nil {
		t.Fatal(err)
	}
	if members != 2 || roster != 1 || uses != 3 {
		t.Fatalf("所属=%d 放送部=%d 使用=%d", members, roster, uses)
	}
}

// 代表者は、自分の団体の招待コードを発行・一覧・取り消しできる（10-FR-51）。行レベルセキュリティの効く役割で確かめる。
func TestRepresentativeInviteCodesHTTP(t *testing.T) {
	srv, pool := goAuthServerSrv(t, false, map[string]string{"DB_APP_ROLE": "hr_app"})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	fy, org := uuid.New(), uuid.New()
	mine, theirs := uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9402, '今年度', true)`, fy)
	exec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'club')`, org)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $3, $4, 'shop', '店'), ($2, $3, $4, 'exhibit', '展示')`, mine, theirs, org, fy)
	login := func(email string) *client {
		exec(`INSERT INTO users (email, name, activated_at) VALUES ($1, $1, now() - interval '1 hour')`, email)
		c := newClient(t, ts)
		c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": email})
		return c
	}
	rep, member := login("rep@example.test"), login("member@example.test")
	exec(`INSERT INTO membership (id, participation_id, person_id, role) SELECT gen_random_uuid(), $1, id, 'representative' FROM person WHERE email = 'rep@example.test'`, mine)
	call := func(c *client, want int, method, path string, body any) []byte {
		t.Helper()
		r := wsCall(t, c, method, path, nil, body)
		if r.status != want {
			t.Fatalf("%s %s: %d（期待 %d） %s", method, path, r.status, want, r.body)
		}
		return r.body
	}
	in := func(p uuid.UUID, role string) map[string]any {
		return map[string]any{"affiliation": "student", "participationId": p, "role": role, "expiresAt": time.Now().Add(time.Hour)}
	}
	var made struct{ ID, Code string }
	if err := json.Unmarshal(call(rep, 201, "POST", "/api/v1/invite-links", in(mine, "cook")), &made); err != nil {
		t.Fatal(err)
	}
	call(rep, 403, "POST", "/api/v1/invite-links", in(theirs, "member"))
	call(rep, 403, "POST", "/api/v1/invite-links", in(mine, "representative"))
	call(member, 403, "GET", "/api/v1/invite-links", nil)
	call(member, 204, "POST", "/api/v1/me/invite-code", map[string]any{"code": made.Code})
	// 使った人は、コードの役割で入る。ただの構成員は発行できない
	call(member, 403, "POST", "/api/v1/invite-links", in(mine, "member"))
	var list []struct {
		ID, Role string
		Uses     int
		Users    []struct{ DisplayName string }
	}
	if err := json.Unmarshal(call(rep, 200, "GET", "/api/v1/invite-links", nil), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != made.ID || list[0].Role != "cook" || list[0].Uses != 1 || len(list[0].Users) != 1 {
		t.Fatalf("一覧: %+v", list)
	}
	call(rep, 204, "DELETE", fmt.Sprintf("/api/v1/invite-links/%s", made.ID), nil)
	call(login("late@example.test"), 410, "POST", "/api/v1/me/invite-code", map[string]any{"code": made.Code})
}
