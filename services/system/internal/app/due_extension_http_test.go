package app_test

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
)

// 団体ごとの締切の延長（11-FR-87）を、行レベルセキュリティの効く接続（hr_app）の HTTP で通して確かめる。
func TestDueExtensionHTTP(t *testing.T) {
	srv, pool := goAuthServerSrv(t, false, map[string]string{"DB_APP_ROLE": "hr_app"})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range []string{"staff", "rep", "rep2"} {
		exec(`INSERT INTO users (email, name, activated_at) VALUES ($1, $2, now() - interval '1 hour')`, u+"@example.test", u)
	}
	exec(`INSERT INTO users (email, name, is_admin, activated_at) VALUES ('admin@example.test', '管理者', true, now() - interval '1 hour')`)
	fy, org, org2, shop, shop2 := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	tmpl, ver, req, sub, sub2 := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9403, '今年度', true)`, fy)
	exec(`INSERT INTO role_assignment (fiscal_year_id, role, person_id) SELECT $1, 'officer', id FROM person WHERE email = 'staff@example.test'`, fy)
	exec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体A', 'club'), ($2, '団体B', 'club')`, org, org2)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $5, 'shop', '焼きそば'), ($3, $4, $5, 'shop', '雑貨')`, shop, org, shop2, org2, fy)
	exec(`INSERT INTO membership (id, participation_id, person_id, role) SELECT gen_random_uuid(), CASE email WHEN 'rep@example.test' THEN $1::uuid ELSE $2::uuid END, id, 'representative' FROM person WHERE email IN ('rep@example.test', 'rep2@example.test')`, shop, shop2)
	exec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, '様式', now())`, tmpl)
	exec(`INSERT INTO form_version (id, template_id, number, schema, published_at) VALUES ($1, $2, 1, '{"type":"object","properties":{"name":{"type":"string"}}}', now())`, ver, tmpl)
	due := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	ext := due.Add(72 * time.Hour)
	exec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, due_at, late_policy, submitter_roles, status, created_at) VALUES ($1, $2, '販売届', $3, true, $4, 'reject', '{representative}', 'published', now())`, req, fy, ver, due)
	exec(`INSERT INTO submission (id, participation_id, requirement_id, status, version, updated_at) VALUES ($1, $2, $5, 'draft', 1, now()), ($3, $4, $5, 'draft', 1, now())`, sub, shop, sub2, shop2, req)

	login := func(name string) *client {
		c := newClient(t, ts)
		c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": name + "@example.test"})
		return c
	}
	admin, staff, rep, rep2 := login("admin"), login("staff"), login("rep"), login("rep2")
	call := func(c *client, want int, method, path string, header map[string]string, body any) []byte {
		t.Helper()
		r := wsCall(t, c, method, "/api/v1"+path, header, body)
		if r.status != want {
			t.Fatalf("%s %s: %d（期待 %d） %s", method, path, r.status, want, r.body)
		}
		return r.body
	}
	path := "/requirements/" + req.String() + "/due-extensions"
	body := func(at time.Time, ids ...uuid.UUID) map[string]any {
		return map[string]any{"participationIds": ids, "dueAt": at, "reason": " 病欠 "}
	}
	submit := func(c *client, want int, id uuid.UUID) {
		t.Helper()
		call(c, want, "POST", "/submissions/"+id.String()+"/submit", map[string]string{"If-Match": "1"}, nil)
	}

	// 延ばせるのは管理者だけ。決まりに合わない延長は 400
	for _, c := range []*client{staff, rep} {
		call(c, 403, "GET", path, nil, nil)
		call(c, 403, "PUT", path, nil, body(ext, shop))
		call(c, 403, "DELETE", path+"/"+shop.String(), nil, nil)
	}
	call(admin, 400, "PUT", path, nil, body(due.Add(-time.Hour), shop))
	call(admin, 400, "PUT", path, nil, body(ext, uuid.New()))
	submit(rep, 409, sub)
	call(admin, 204, "PUT", path, nil, body(ext, shop))

	var list struct {
		DueAt time.Time
		Items []struct {
			ParticipationID                                            uuid.UUID
			OrganizationName, ParticipationName, Reason, GrantedByName string
			DueAt                                                      time.Time
		}
	}
	if err := json.Unmarshal(call(admin, 200, "GET", path, nil, nil), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || !list.DueAt.Equal(due) || !list.Items[0].DueAt.Equal(ext) || list.Items[0].Reason != "病欠" || list.Items[0].GrantedByName != "管理者" {
		t.Fatalf("一覧: %+v", list)
	}

	// 団体には自分の締切が見え、知らせが届く。ほかの団体は変わらない。延ばした理由は見えない
	dueOf := func(c *client, p uuid.UUID) time.Time {
		t.Helper()
		var out []struct{ DueAt time.Time }
		b := call(c, 200, "GET", "/participations/"+p.String()+"/submission-summaries", nil, nil)
		if err := json.Unmarshal(b, &out); err != nil || len(out) != 1 {
			t.Fatalf("要約: %s %v", b, err)
		}
		return out[0].DueAt
	}
	if a, b := dueOf(rep, shop), dueOf(rep2, shop2); !a.Equal(ext) || !b.Equal(due) {
		t.Fatalf("団体の締切: %v %v", a, b)
	}
	notices := func(c *client) (titles []string) {
		t.Helper()
		for _, it := range wsRows(t, wsCall(t, c, "GET", "/api/v1/inbox?kind=notice", nil, nil)) {
			titles = append(titles, it["title"].(string))
		}
		return titles
	}
	deliver := func(c *client, n int) {
		t.Helper()
		if _, err := srv.Dispatcher.DispatchBatch(tx.WithSystem(t.Context()), 100); err != nil {
			t.Fatal(err)
		}
		if got := notices(c); len(got) != n {
			t.Fatalf("知らせ: %v（期待 %d件）", got, n)
		}
	}
	deliver(rep, 1)
	if got := notices(rep); got[0] != "締切の変更: 販売届" {
		t.Fatalf("知らせ: %v", got)
	}

	// 提出の状況（スタッフ）では、延ばした団体のセルにだけ出る
	var matrix struct {
		Rows []struct {
			ParticipationID uuid.UUID
			Cells           []struct{ ExtendedDueAt *time.Time }
		}
	}
	if err := json.Unmarshal(call(staff, 200, "GET", "/fiscal-years/"+fy.String()+"/submission-matrix", nil, nil), &matrix); err != nil {
		t.Fatal(err)
	}
	for _, r := range matrix.Rows {
		if got := r.Cells[0].ExtendedDueAt; (r.ParticipationID == shop) != (got != nil && got.Equal(ext)) {
			t.Fatalf("状況の表: %+v", matrix)
		}
	}
	var table []struct {
		ParticipationID uuid.UUID
		ExtendedDueAt   *time.Time
	}
	if err := json.Unmarshal(call(staff, 200, "GET", "/requirements/"+req.String()+"/submissions-table", nil, nil), &table); err != nil {
		t.Fatal(err)
	}
	for _, r := range table {
		if (r.ParticipationID == shop) != (r.ExtendedDueAt != nil) {
			t.Fatalf("フォームごとの表: %+v", table)
		}
	}

	// 取り消すと元の締切に戻る。もう一度延ばすと出せて、延ばしていない団体は出せない
	call(admin, 204, "DELETE", path+"/"+shop.String(), nil, nil)
	call(admin, 404, "DELETE", path+"/"+shop.String(), nil, nil)
	if a := dueOf(rep, shop); !a.Equal(due) {
		t.Fatalf("取り消した後の締切: %v", a)
	}
	submit(rep, 409, sub)
	deliver(rep, 2)
	call(admin, 204, "PUT", path, nil, body(ext, shop))
	submit(rep, 200, sub)
	deliver(rep, 3)
	submit(rep2, 409, sub2)
	var late bool
	if err := pool.QueryRow(t.Context(), `SELECT late FROM submission WHERE id = $1`, sub).Scan(&late); err != nil || late {
		t.Fatalf("遅延の印: %v %v", late, err)
	}
	if n := len(notices(rep2)); n != 0 {
		t.Fatalf("延ばしていない団体に知らせた: %v", notices(rep2))
	}
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_event WHERE action LIKE 'requirement.due_ext%' AND changes::text NOT LIKE '%病欠%'`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("操作履歴: %d %v", n, err)
	}
}
