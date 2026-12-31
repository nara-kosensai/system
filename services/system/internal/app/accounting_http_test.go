package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// 予算（計画書「使う人と画面」）を、行レベルセキュリティの効く接続（hr_app）の HTTP で通して確かめる。
// 会計の担当は全部・動かせる。委員長は全部見られるが動かせない。部長は自分の部署だけ見られ、総額は見えない。ほかの人は入れない。
func TestAccountingBudgetHTTP(t *testing.T) {
	srv, pool := goAuthServerSrv(t, false, map[string]string{"DB_APP_ROLE": "hr_app"})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range []string{"acct", "chair", "head", "member"} {
		exec(`INSERT INTO users (email, name, activated_at) VALUES ($1, $2, now() - interval '1 hour')`, u+"@example.test", u)
	}
	exec(`INSERT INTO users (email, name, is_admin, activated_at) VALUES ('admin@example.test', '管理者', true, now() - interval '1 hour')`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('exec@example.test', 'exec', now() - interval '1 hour')`)
	// 管理の「幹部」の設定（旧 user_roles の kind=manager）
	exec(`INSERT INTO departments (name) VALUES ('旧部署（幹部の設定の確認用）')`)
	exec(`INSERT INTO user_roles (user_id, department_id, requires_availability, kind)
SELECT u.id, d.id, false, 'manager' FROM users u, departments d WHERE u.email = 'exec@example.test' AND d.name = '旧部署（幹部の設定の確認用）'`)
	fy, planning, pr := uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9403, '今年度', true)`, fy)
	exec(`INSERT INTO department (id, name) VALUES ($1, '企画部'), ($2, '広報部')`, planning, pr)
	exec(`INSERT INTO accounting_staff (fiscal_year_id, person_id) SELECT $1, id FROM person WHERE email = 'acct@example.test'`, fy)
	exec(`INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position)
SELECT gen_random_uuid(), id, $1, $2, 'chair' FROM person WHERE email = 'chair@example.test'`, fy, planning)
	exec(`INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position)
SELECT gen_random_uuid(), id, $1, $2, 'head' FROM person WHERE email = 'head@example.test'`, fy, planning)

	login := func(name string) *client {
		c := newClient(t, ts)
		c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": name + "@example.test"})
		return c
	}
	admin, acct, chair, head, member := login("admin"), login("acct"), login("chair"), login("head"), login("member")
	exec_ := login("exec")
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
	q := "/accounting/budget?fiscalYearId=" + fy.String()

	// 管理者と会計の担当は、総額を決めて配当・融通ができる
	call(admin, http.StatusNoContent, "PUT", "/accounting/budget/sources/committee_fee", map[string]any{"fiscalYearId": fy, "totalYen": 1800000})
	call(acct, http.StatusCreated, "POST", "/accounting/budget/allocations", map[string]any{"fiscalYearId": fy, "source": "committee_fee", "deptId": planning, "amountYen": 550000, "reason": "予算案"})
	call(acct, http.StatusCreated, "POST", "/accounting/budget/allocations", map[string]any{"fiscalYearId": fy, "source": "committee_fee", "deptId": pr, "amountYen": 250000})
	// 配当を減らす: 部長は使えない。使った額より下にはできない。できる範囲なら、未配当へ戻る
	call(head, http.StatusForbidden, "POST", "/accounting/budget/reductions", map[string]any{"fiscalYearId": fy, "source": "committee_fee", "deptId": planning, "amountYen": 1000})
	call(acct, http.StatusConflict, "POST", "/accounting/budget/reductions", map[string]any{"fiscalYearId": fy, "source": "committee_fee", "deptId": pr, "amountYen": 250001})
	call(acct, http.StatusCreated, "POST", "/accounting/budget/reductions", map[string]any{"fiscalYearId": fy, "source": "committee_fee", "deptId": pr, "amountYen": 1000, "reason": "見積もりの差"})
	tr := call(acct, http.StatusCreated, "POST", "/accounting/budget/transfers", map[string]any{"fiscalYearId": fy, "source": "committee_fee", "fromDeptId": planning, "toDeptId": pr, "amountYen": 100000})
	id, _ := tr["id"].(string)
	call(acct, http.StatusConflict, "POST", "/accounting/budget/transfers", map[string]any{"fiscalYearId": fy, "source": "committee_fee", "fromDeptId": pr, "toDeptId": planning, "amountYen": 9999999})
	call(acct, http.StatusCreated, "POST", "/accounting/budget/spends", map[string]any{"fiscalYearId": fy, "source": "committee_fee", "deptId": pr, "amountYen": 50000})
	call(acct, http.StatusCreated, "POST", "/accounting/budget/transfers/"+id+"/reverse?fiscalYearId="+fy.String(), nil)

	// 会計の担当は全部見られる（総額・未配当を含む）
	full := call(acct, http.StatusOK, "GET", q, nil)
	sources := full["sources"].([]any)
	sc := sources[0].(map[string]any)
	if sc["totalYen"] == nil || sc["unallocatedYen"] == nil {
		t.Fatalf("会計の担当には総額が必要: %v", sc)
	}
	if len(full["movements"].([]any)) != 5 {
		t.Fatalf("予算の動きは 5 件（配当 2・配当を減らす・融通・取り消し）: %v", full["movements"])
	}

	// 委員長は全部見られるが、動かせない
	call(chair, http.StatusOK, "GET", q, nil)
	call(chair, http.StatusForbidden, "POST", "/accounting/budget/allocations", map[string]any{"fiscalYearId": fy, "source": "committee_fee", "deptId": pr, "amountYen": 1})

	// 部長（幹部の設定なし）は自分の部署だけ。総額と未配当は返らず、動かせない
	hv := call(head, http.StatusOK, "GET", q, nil)
	for _, raw := range hv["sources"].([]any) {
		s := raw.(map[string]any)
		if s["totalYen"] != nil || s["unallocatedYen"] != nil {
			t.Fatalf("部長には総額と未配当を返さない: %v", s)
		}
		for _, d := range s["departments"].([]any) {
			if d.(map[string]any)["deptId"] != planning.String() {
				t.Fatalf("部長に別の部署が見えている: %v", d)
			}
		}
	}
	// 管理の「幹部」の設定の人は、全部署を見られる（動かすのは会計の担当と管理者だけ）
	ev := call(exec_, http.StatusOK, "GET", q, nil)
	for _, raw := range ev["sources"].([]any) {
		s := raw.(map[string]any)
		if s["source"] == "committee_fee" && (s["totalYen"] == nil || len(s["departments"].([]any)) != 2) {
			t.Fatalf("幹部の設定の人は全部署を見られるはず: %v", s)
		}
	}
	call(exec_, http.StatusForbidden, "POST", "/accounting/budget/allocations", map[string]any{"fiscalYearId": fy, "source": "committee_fee", "deptId": planning, "amountYen": 1})
	call(head, http.StatusForbidden, "POST", "/accounting/budget/allocations", map[string]any{"fiscalYearId": fy, "source": "committee_fee", "deptId": planning, "amountYen": 1})

	// 会計の担当を決めるのは管理者だけ。一覧は全部を見られる人（管理者・会計の担当・委員長）
	memberID := wsPersonID(t, pool, "member@example.test")
	staffQ := "/accounting/staff?fiscalYearId=" + fy.String()
	call(acct, http.StatusForbidden, "POST", "/accounting/staff", map[string]any{"fiscalYearId": fy, "personId": memberID})
	call(admin, http.StatusNoContent, "POST", "/accounting/staff", map[string]any{"fiscalYearId": fy, "personId": memberID})
	list := call(admin, http.StatusOK, "GET", staffQ, nil)
	if n := len(list["items"].([]any)); n != 2 {
		t.Fatalf("会計の担当は 2 人のはず（acct と member）: %d", n)
	}
	call(acct, http.StatusOK, "GET", staffQ, nil)
	call(chair, http.StatusOK, "GET", staffQ, nil)
	call(head, http.StatusForbidden, "GET", staffQ, nil)
	call(admin, http.StatusNoContent, "DELETE", "/accounting/staff/"+memberID.String()+"?fiscalYearId="+fy.String(), nil)

	// 自分の権限（メニューに出すかを決める）。役割のない人は、見られないだけでエラーにはしない
	meQ := "/accounting/me?fiscalYearId=" + fy.String()
	if m := call(acct, http.StatusOK, "GET", meQ, nil); m["canManage"] != true || m["canView"] != true {
		t.Fatalf("会計の担当の権限: %v", m)
	}
	if m := call(head, http.StatusOK, "GET", meQ, nil); m["canManage"] != false || m["canView"] != true {
		t.Fatalf("部長の権限: %v", m)
	}
	if m := call(member, http.StatusOK, "GET", meQ, nil); m["canManage"] != false || m["canView"] != false {
		t.Fatalf("役割のない人の権限: %v", m)
	}

	// 融通の依頼: 受け取る側の部長は頼める（自分の部署が受け取る分だけ）。会計の担当が受けると融通になり、決まったものは変えられない
	reqQ := "/accounting/budget/transfer-requests?fiscalYearId=" + fy.String()
	reqBody := func(to, from uuid.UUID, amount int64) map[string]any {
		return map[string]any{"fiscalYearId": fy, "source": "committee_fee", "fromDeptId": from, "toDeptId": to, "amountYen": amount, "reason": "景品"}
	}
	call(member, http.StatusForbidden, "POST", "/accounting/budget/transfer-requests", reqBody(planning, pr, 20000))
	call(head, http.StatusForbidden, "POST", "/accounting/budget/transfer-requests", reqBody(pr, planning, 5000))
	created := call(head, http.StatusCreated, "POST", "/accounting/budget/transfer-requests", reqBody(planning, pr, 20000))
	reqID := created["id"].(string)
	call(acct, http.StatusNoContent, "POST", "/accounting/budget/transfer-requests/"+reqID+"/accept?fiscalYearId="+fy.String(), nil)
	call(acct, http.StatusConflict, "POST", "/accounting/budget/transfer-requests/"+reqID+"/accept?fiscalYearId="+fy.String(), nil)
	declined := call(head, http.StatusCreated, "POST", "/accounting/budget/transfer-requests", reqBody(planning, pr, 1000))
	call(acct, http.StatusNoContent, "POST", "/accounting/budget/transfer-requests/"+declined["id"].(string)+"/decline?fiscalYearId="+fy.String(), nil)
	reqList := call(acct, http.StatusOK, "GET", reqQ, nil)
	if items := reqList["items"].([]any); len(items) != 2 {
		t.Fatalf("依頼は 2 件のはず: %v", items)
	}
	call(head, http.StatusOK, "GET", reqQ, nil)
	call(member, http.StatusForbidden, "GET", reqQ, nil)

	// 役割のない人は入れない
	call(member, http.StatusForbidden, "GET", q, nil)
	call(member, http.StatusForbidden, "PUT", "/accounting/budget/sources/sponsor_aid", map[string]any{"fiscalYearId": fy, "totalYen": 1})
}

// wsPersonID は、メールの人の id を返す。
func wsPersonID(t *testing.T, pool interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, email string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(t.Context(), `SELECT id FROM person WHERE email = $1`, email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
