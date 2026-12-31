package app_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// 学生が団体と参加を自分で作り、代表者として招待コードを配り、構成員が抜けて、消し、作り直せることを、
// 行レベルセキュリティの効く接続（hr_app）の HTTP で通して確かめる（10-FR-79・73・53）。
func TestMyParticipationHTTP(t *testing.T) {
	srv, pool := goAuthServerSrv(t, false, map[string]string{"DB_APP_ROLE": "hr_app"})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"rep", "new", "other"} {
		exec(`INSERT INTO users (email, name, activated_at) VALUES ($1, $2, now() - interval '1 hour')`, n+"@example.test", n)
	}
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9402, '今年度', true)`, uuid.New())
	login := func(n string) *client {
		c := newClient(t, ts)
		c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": n + "@example.test"})
		return c
	}
	rep, newcomer, other, admin := login("rep"), login("new"), login("other"), login("admin")
	exec(`UPDATE person SET affiliation = 'student', microsoft_linked = true WHERE email IN ('rep@example.test', 'new@example.test', 'other@example.test')`)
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
	// 自分の参加の一覧から、一件を探す（なければ nil）
	mine := func(c *client, pid string) map[string]any {
		t.Helper()
		for _, r := range wsRows(t, wsCall(t, c, "GET", "/api/v1/me/participations", nil, nil)) {
			if r["id"] == pid {
				return r
			}
		}
		return nil
	}
	create := func(c *client, want int, kind, orgKind, orgName, name string) map[string]any {
		return call(c, want, "POST", "/me/participations", map[string]any{"kind": kind, "organizationKind": orgKind, "organizationName": orgName, "name": name})
	}

	// ---- 作る ----
	call(admin, 403, "POST", "/me/participations", map[string]any{"kind": "shop", "organizationKind": "club", "organizationName": "団体A", "name": "A店"})
	create(rep, 400, "bogus", "club", "団体A", "A店")
	// 模擬店の代表者は、学年の登録（3年生以上）が要る（10-FR-43・80）。ほかの区分は要らない
	rule := func(want string, m map[string]any) {
		t.Helper()
		if m["rule"] != want {
			t.Fatalf("規則: %v（期待 %s）", m, want)
		}
	}
	if g := call(rep, 200, "GET", "/me/grade", nil); g["canRegister"] != true || g["grade"] != nil {
		t.Fatalf("学年の初め: %v", g)
	}
	rule("grade-required", create(rep, 409, "shop", "club", "団体A", "A店"))
	call(rep, 204, "PUT", "/me/grade", map[string]any{"grade": 2})
	rule("shop-representative-grade", create(rep, 409, "shop", "club", "団体A", "A店"))
	call(rep, 400, "PUT", "/me/grade", map[string]any{"grade": 6})
	call(rep, 204, "PUT", "/me/grade", map[string]any{"grade": 3})
	if g := call(rep, 200, "GET", "/me/grade", nil); g["grade"] != float64(3) {
		t.Fatalf("登録した学年: %v", g)
	}
	exec(`UPDATE person SET affiliation = 'teacher' WHERE email = 'admin@example.test'`)
	if g := call(admin, 200, "GET", "/me/grade", nil); g["canRegister"] != false {
		t.Fatalf("教員の学年: %v", g)
	}
	call(admin, 403, "PUT", "/me/grade", map[string]any{"grade": 3})
	pb := create(rep, 201, "shop", "club", "団体A", "A店")["id"].(string)
	if m := create(rep, 409, "shop", "circle", "団体A2", "A店2"); m["rule"] != "one-organization-per-kind" {
		t.Fatalf("同じ区分の二つ目: %v", m)
	}
	r := mine(rep, pb)
	if r == nil {
		t.Fatal("作った参加が自分の一覧に出ない")
	}
	if ms := r["memberships"].([]any); len(ms) != 1 || ms[0].(map[string]any)["role"] != "representative" {
		t.Fatalf("代表者になっていない: %v", ms)
	}

	// ---- 招待コードの役割は、参加の種類に合うものだけ（10-FR-81）。管理者も同じ ----
	invite := func(c *client, want int, pid, role string) map[string]any {
		return call(c, want, "POST", "/invite-links", map[string]any{"affiliation": "student", "participationId": pid, "role": role, "expiresAt": time.Now().Add(time.Hour)})
	}
	rule("role-kind", invite(rep, 409, pb, "performer"))
	rule("role-kind", invite(admin, 409, pb, "performer"))
	stage := create(rep, 201, "stage", "club", "団体A", "A企画")["id"].(string)
	rule("role-kind", invite(rep, 409, stage, "cook"))
	invite(rep, 201, stage, "performer")
	invite(rep, 201, pb, "cook")

	// ---- 使っている人を探して足す。名字だけを返す（10-FR-72） ----
	exec(`UPDATE users SET name = '山田 花子', first_login_confirmed_at = now() WHERE email = 'new@example.test'`)
	exec(`UPDATE person SET display_name = '山田 花子' WHERE email = 'new@example.test'`)
	exec(`UPDATE users SET name = '山田 未使用', first_login_confirmed_at = NULL WHERE email = 'other@example.test'`)
	exec(`UPDATE person SET display_name = '山田 未使用' WHERE email = 'other@example.test'`)
	// users の更新は所属をメールから決め直すので、学生に戻す
	exec(`UPDATE person SET affiliation = 'student', microsoft_linked = true WHERE email IN ('new@example.test', 'other@example.test')`)
	// 招待コードなどで自分で登録した人は、旧 users の行がない
	exec(`INSERT INTO person (id, email, display_name, affiliation, status, activated_at) VALUES ($1, 'direct@example.test', '川上 次郎', 'student', 'active', now())`, uuid.New())
	exec(`INSERT INTO person (id, email, display_name, affiliation, status) VALUES ($1, 'gone@example.test', '川下 三郎', 'student', 'suspended')`, uuid.New())
	search := func(c *client, want int, pid, q string) []byte {
		t.Helper()
		r := wsCall(t, c, "GET", "/api/v1/participations/"+pid+"/people-search?q="+url.QueryEscape(q), nil, nil)
		if r.status != want {
			t.Fatalf("検索 %q: %d（期待 %d） %s", q, r.status, want, r.body)
		}
		return r.body
	}
	for _, q := range []string{"山", "山田", "山田花子", "山田　花子", "NEW@example.test"} {
		b := search(rep, 200, stage, q)
		var hits []map[string]any
		if err := json.Unmarshal(b, &hits); err != nil || len(hits) != 1 || hits[0]["surname"] != "山田" || len(hits[0]) != 3 {
			t.Fatalf("検索 %q: %s %v", q, b, err)
		}
		if strings.Contains(string(b), "花子") || strings.Contains(string(b), "example.test") {
			t.Fatalf("名字のほかを返した: %s", b)
		}
	}
	if b := string(search(rep, 200, stage, "川")); !strings.Contains(b, "川上") || strings.Contains(b, "川下") {
		t.Fatalf("登録した人だけが見つかるはず: %s", b)
	}
	// 名だけ・メールの一部・ワイルドカードでは見つからない
	for _, q := range []string{"花子", "山田花", "new", "%", "_"} {
		if b := strings.TrimSpace(string(search(rep, 200, stage, q))); b != "[]" {
			t.Fatalf("検索 %q で見つかった: %s", q, b)
		}
	}
	search(rep, 400, stage, " ")
	if r := wsCall(t, other, "GET", "/api/v1/participations/"+stage+"/people-search?q=a", nil, nil); r.status != 403 && r.status != 404 {
		t.Fatalf("関係のない人の検索: %d", r.status)
	}
	var found []map[string]any
	_ = json.Unmarshal(search(rep, 200, stage, "山田"), &found)
	who := found[0]["personId"]
	rule("role-kind", call(rep, 409, "POST", "/participations/"+stage+"/memberships", map[string]any{"personId": who, "role": "seller"}))
	rule("representative-admin-only", call(rep, 409, "POST", "/participations/"+stage+"/memberships", map[string]any{"personId": who, "role": "representative"}))
	added := call(rep, 201, "POST", "/participations/"+stage+"/memberships", map[string]any{"personId": who, "role": "performer"})["id"].(string)
	if b := search(rep, 200, stage, "山田"); !strings.Contains(string(b), `"alreadyMember":true`) {
		t.Fatalf("登録済みにならない: %s", b)
	}
	call(newcomer, 403, "GET", "/participations/"+stage+"/people-search?q=a", nil)
	call(rep, 204, "DELETE", "/participations/"+stage+"/memberships/"+added, nil)

	// ---- 名簿の取り込みは管理者だけ（10-FR-60） ----
	var org, year string
	if err := pool.QueryRow(t.Context(), `SELECT organization_id, fiscal_year_id FROM participation WHERE id = $1`, pb).Scan(&org, &year); err != nil {
		t.Fatal(err)
	}
	csv := map[string]any{"csvBase64": base64.StdEncoding.EncodeToString([]byte("参加,種類,氏名,メール,役割\nA店,shop,山田,new@example.test,member\n"))}
	base := "/organizations/" + org + "/fiscal-years/" + year
	for _, p := range []string{"/roster-import/preview", "/roster-import", "/roster-import-jobs"} {
		call(rep, 403, "POST", base+p, csv)
	}
	call(admin, 200, "POST", base+"/roster-import/preview", csv)

	// ---- 代表者が招待コードを発行して構成員を入れる。構成員がいる間は消せない ----
	code := call(rep, 201, "POST", "/invite-links", map[string]any{"affiliation": "student", "participationId": pb, "role": "member", "expiresAt": time.Now().Add(time.Hour)})["code"].(string)
	call(newcomer, 204, "POST", "/me/invite-code", map[string]any{"code": code})
	mid := mine(newcomer, pb)["memberships"].([]any)[0].(map[string]any)["id"].(string)
	if m := call(rep, 409, "DELETE", "/me/participations/"+pb, nil); m["rule"] != "members-remain" {
		t.Fatalf("構成員がいるのに消せた: %v", m)
	}
	call(newcomer, 403, "DELETE", "/me/participations/"+pb, nil)
	call(other, 404, "DELETE", "/me/participations/"+pb, nil)
	// 構成員が抜けてから、代表者が消す
	call(newcomer, 204, "DELETE", "/me/participations/"+pb+"/memberships/"+mid, nil)
	call(rep, 204, "DELETE", "/me/participations/"+pb, nil)
	if mine(rep, pb) != nil {
		t.Fatal("消した参加が一覧に残っている")
	}
	var left int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM participation WHERE id = $1`, pb).Scan(&left); err != nil || left != 0 {
		t.Fatalf("参加が残っている: %d %v", left, err)
	}
	// 同じ区分は作り直せる
	pb = create(rep, 201, "shop", "club", "団体A", "A店")["id"].(string)

	// ---- 申請だけがあるときは消せる（未承認の申請は構成員に数えない） ----
	pe := create(other, 201, "exhibit", "club", "団体C", "C展示")["id"].(string)
	if _, err := pool.Exec(t.Context(), `INSERT INTO membership_request (id, participation_id, person_id, requested_at) SELECT gen_random_uuid(), $1, id, now() FROM person WHERE email = 'new@example.test'`, pe); err != nil {
		t.Fatal(err)
	}
	call(other, 204, "DELETE", "/me/participations/"+pe, nil)
	if mine(other, pe) != nil {
		t.Fatal("申請だけの参加が消えていない")
	}
}
