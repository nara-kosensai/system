package app_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

// 資料（SPEC-25）を、行レベルセキュリティの効く接続（hr_app）の HTTP で通して確かめる。
// 載せる → 対象の団体だけに見える → 代表者が確認する → 差し替えると未確認に戻り、前の版は団体から読めない → 消す。
func TestMaterialsHTTP(t *testing.T) {
	srv, pool := goAuthServerSrv(t, false, map[string]string{"DB_APP_ROLE": "hr_app"})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range []string{"staff", "staff2", "rep", "member", "teacher", "exhibitor", "dry", "outsider"} {
		exec(`INSERT INTO users (email, name, activated_at) VALUES ($1, $2, now() - interval '1 hour')`, u+"@example.test", u)
	}
	exec(`INSERT INTO users (email, name, is_admin, activated_at) VALUES ('admin@example.test', '管理者', true, now() - interval '1 hour')`)
	fy, org, org2 := uuid.New(), uuid.New(), uuid.New()
	shop, dryShop, exhibit := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9402, '今年度', true)`, fy)
	exec(`INSERT INTO role_assignment (fiscal_year_id, role, person_id) SELECT $1, 'officer', id FROM person WHERE email IN ('staff@example.test', 'staff2@example.test')`, fy)
	exec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体A', 'club'), ($2, '団体B', 'club')`, org, org2)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, extra) VALUES
($1, $4, $5, 'shop', '焼きそば', '{"food":"yes"}'), ($2, $6, $5, 'shop', '雑貨', '{"food":"no"}'), ($3, $4, $5, 'exhibit', '展示', '{}')`, shop, dryShop, exhibit, org, fy, org2)
	join := func(p uuid.UUID, who, role string) {
		exec(`INSERT INTO membership (id, participation_id, person_id, role) SELECT gen_random_uuid(), $1, id, $3 FROM person WHERE email = $2`, p, who+"@example.test", role)
	}
	join(shop, "rep", "representative")
	join(shop, "member", "member")
	join(dryShop, "dry", "representative")
	join(exhibit, "exhibitor", "representative")
	exec(`INSERT INTO participation_advisor (participation_id, person_id, fiscal_year_id) SELECT $1, id, $2 FROM person WHERE email = 'teacher@example.test'`, shop, fy)

	login := func(name string) *client {
		c := newClient(t, ts)
		c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": name + "@example.test"})
		return c
	}
	staff, staff2, admin, rep, member, teacher := login("staff"), login("staff2"), login("admin"), login("rep"), login("member"), login("teacher")
	exhibitor, dry, outsider := login("exhibitor"), login("dry"), login("outsider")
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
	upload := func(c *client, name string) string {
		t.Helper()
		m := call(c, 201, "POST", "/files", map[string]any{"name": name, "contentBase64": base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 " + name))})
		return m["id"].(string)
	}
	notices := func(c *client) []string {
		t.Helper()
		var out []string
		for _, it := range wsRows(t, wsCall(t, c, "GET", "/api/v1/inbox?kind=notice", nil, nil)) {
			if it["source"] == "materials" {
				out = append(out, it["title"].(string)+"|"+it["body"].(string)+"|"+it["link"].(string))
			}
		}
		return out
	}

	v1, v2, foreign := upload(staff, "v1.pdf"), upload(staff2, "v2.pdf"), upload(rep, "rep.pdf")
	content := func(over map[string]any) map[string]any {
		b := map[string]any{"title": "衛生の手引き", "description": "", "targetKinds": []string{"shop"}, "askConfirm": true,
			"targetConditions": []map[string]any{{"key": "food", "values": []string{"yes"}}}}
		for k, v := range over {
			b[k] = v
		}
		return b
	}
	create := map[string]any{"fiscalYearId": fy, "fileId": v1, "notify": true}

	// 載せられるのは、スタッフと管理者だけ。ほかの人のファイル・決まりに合わない対象は 400
	call(rep, 403, "POST", "/materials", content(map[string]any{"fiscalYearId": fy, "fileId": foreign, "notify": true}))
	call(rep, 403, "GET", "/materials?fiscalYearId="+fy.String(), nil)
	call(staff, 400, "POST", "/materials", content(map[string]any{"fiscalYearId": fy, "fileId": foreign, "notify": true}))
	call(staff, 400, "POST", "/materials", content(map[string]any{"fiscalYearId": fy, "fileId": v1, "notify": true, "targetKinds": []string{"shop", "exhibit"}}))
	id := call(staff, 201, "POST", "/materials", content(create))["id"].(string)

	// 対象の団体だけに見える。知らせも対象の構成員だけ（代表者には確認のお願いを添える）
	shown := func(c *client, p uuid.UUID) (items []any, canConfirm bool) {
		t.Helper()
		m := call(c, 200, "GET", "/participations/"+p.String()+"/materials", nil)
		return m["items"].([]any), m["canConfirm"].(bool)
	}
	for _, tc := range []struct {
		name string
		c    *client
		can  bool
	}{{"代表者", rep, true}, {"構成員", member, false}, {"担当教員", teacher, false}, {"スタッフ", staff, false}} {
		items, can := shown(tc.c, shop)
		if len(items) != 1 || can != tc.can {
			t.Fatalf("%s: %v %v", tc.name, items, can)
		}
	}
	for _, x := range []struct {
		c *client
		p uuid.UUID
	}{{dry, dryShop}, {exhibitor, exhibit}} {
		if items, _ := shown(x.c, x.p); len(items) != 0 {
			t.Fatalf("対象でない団体に見えた: %v", items)
		}
		if n := notices(x.c); len(n) != 0 {
			t.Fatalf("対象でない団体に知らせた: %v", n)
		}
	}
	call(outsider, 404, "GET", "/participations/"+shop.String()+"/materials", nil)
	link := "|/orgs/" + shop.String() + "/materials"
	if n := notices(rep); len(n) != 1 || n[0] != "新しい資料: 衛生の手引き|内容を読んで「確認した」を押してください。"+link {
		t.Fatalf("代表者への知らせ: %v", n)
	}
	if n := notices(member); len(n) != 1 || n[0] != "新しい資料: 衛生の手引き|"+link {
		t.Fatalf("構成員への知らせ: %v", n)
	}
	read := func(c *client, want int, file string) {
		t.Helper()
		call(c, want, "GET", "/files/"+file+"/content", nil)
	}
	for _, c := range []*client{rep, member, teacher, staff2, admin} {
		read(c, 200, v1)
	}
	for _, c := range []*client{dry, exhibitor, outsider} {
		read(c, 404, v1)
	}

	// 確認は代表者だけ。管理者も代わりにはできない。二度押しても同じ
	confirm := func(c *client, want, version int) {
		t.Helper()
		call(c, want, "POST", "/participations/"+shop.String()+"/materials/"+id+"/confirm", map[string]any{"version": version})
	}
	confirm(member, 403, 1)
	confirm(admin, 403, 1)
	confirm(rep, 409, 2)
	confirm(rep, 204, 1)
	confirm(rep, 204, 1)
	call(dry, 404, "POST", "/participations/"+dryShop.String()+"/materials/"+id+"/confirm", map[string]any{"version": 1})
	summary := func() (float64, float64) {
		t.Helper()
		m := call(staff, 200, "GET", "/materials?fiscalYearId="+fy.String(), nil)["items"].([]any)[0].(map[string]any)
		return m["targetCount"].(float64), m["confirmedCount"].(float64)
	}
	if total, done := summary(); total != 1 || done != 1 {
		t.Fatalf("確認の数: %v/%v", done, total)
	}
	orgs := call(staff, 200, "GET", "/materials/"+id, nil)["organizations"].([]any)
	if o := orgs[0].(map[string]any); len(orgs) != 1 || o["confirmedBy"] != "rep" || o["confirmedAt"] == nil {
		t.Fatalf("団体ごとの確認: %v", orgs)
	}
	call(rep, 404, "GET", "/materials/"+id, nil)

	// 差し替え: 知らせが届き、確認は取り直し。前の版は団体から読めず、スタッフは読める
	call(rep, 404, "POST", "/materials/"+id+"/versions", map[string]any{"fileId": foreign, "notify": true})
	call(staff2, 204, "POST", "/materials/"+id+"/versions", map[string]any{"fileId": v2, "notify": true})
	if total, done := summary(); total != 1 || done != 0 {
		t.Fatalf("差し替えた後の確認の数: %v/%v", done, total)
	}
	if n := notices(rep); len(n) != 2 {
		t.Fatalf("差し替えの知らせ: %v", n)
	}
	read(rep, 404, v1)
	read(rep, 200, v2)
	read(staff, 200, v1)
	confirm(rep, 409, 1)
	confirm(rep, 204, 2)
	if v := call(staff, 200, "GET", "/materials/"+id, nil)["versions"].([]any); len(v) != 2 || v[0].(map[string]any)["number"].(float64) != 2 {
		t.Fatalf("版: %v", v)
	}

	// 対象を変えると、外れた団体からは見えず、ファイルも読めない。知らせは出ない
	call(staff, 204, "PUT", "/materials/"+id, content(map[string]any{"targetKinds": []string{"exhibit"}, "targetConditions": []any{}}))
	if items, _ := shown(rep, shop); len(items) != 0 {
		t.Fatalf("対象から外れた団体に見えた: %v", items)
	}
	read(rep, 404, v2)
	read(exhibitor, 200, v2)
	if n := notices(exhibitor); len(n) != 0 {
		t.Fatalf("対象の変更で知らせた: %v", n)
	}

	// 消すと、だれからも見えない
	call(staff, 204, "DELETE", "/materials/"+id, nil)
	call(staff, 404, "DELETE", "/materials/"+id, nil)
	read(exhibitor, 404, v2)
	if items, _ := shown(exhibitor, exhibit); len(items) != 0 {
		t.Fatalf("消した資料が見えた: %v", items)
	}
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_event WHERE action LIKE 'material.%' AND resource_id = $1`, id).Scan(&n); err != nil || n != 7 {
		t.Fatalf("操作履歴: %d %v", n, err)
	}
}
