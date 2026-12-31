package app_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// 任意の名前の財源（協賛など）を、HTTP で通して確かめる。
// 総額をまとめて決める → 協賛を足す → 配当 → 領収書を登録・提出・確定 → 予算と決算に名前が出る。
// 配った額を下回る総額は 409 で、ほかの項目も変わらない。使っている財源は消せず、使っていなければ消せる。
func TestAccountingCustomSourceHTTP(t *testing.T) {
	srv, pool := goAuthServerSrv(t, false, map[string]string{"DB_APP_ROLE": "hr_app"})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range []string{"acct", "member", "head"} {
		exec(`INSERT INTO users (email, name, activated_at) VALUES ($1, $2, now() - interval '1 hour')`, u+"@example.test", u)
	}
	exec(`INSERT INTO users (email, name, is_admin, activated_at) VALUES ('admin@example.test', '管理者', true, now() - interval '1 hour')`)
	fy, fy2, planning, pr := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9405, '今年度', true)`, fy)
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9406, '来年度', false)`, fy2)
	exec(`INSERT INTO department (id, name) VALUES ($1, '企画部'), ($2, '広報部')`, planning, pr)
	exec(`INSERT INTO accounting_staff (fiscal_year_id, person_id) SELECT $1, id FROM person WHERE email = 'acct@example.test'`, fy)
	exec(`INSERT INTO accounting_staff (fiscal_year_id, person_id) SELECT $1, id FROM person WHERE email = 'acct@example.test'`, fy2)
	exec(`INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position)
SELECT gen_random_uuid(), id, $1, $2, 'head' FROM person WHERE email = 'head@example.test'`, fy, planning)
	headID := wsPersonID(t, pool, "head@example.test")

	login := func(name string) *client {
		c := newClient(t, ts)
		c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": name + "@example.test"})
		return c
	}
	acct, member, head, admin := login("acct"), login("member"), login("head"), login("admin")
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
		m := call(c, http.StatusCreated, "POST", "/files", map[string]any{"name": name, "contentBase64": base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 custom " + name))})
		return m["id"].(string)
	}
	acctPDF := upload(acct, "acct.pdf")

	q := "?fiscalYearId=" + fy.String()
	setSources := func(c *client, want int, items []any, remove ...string) {
		t.Helper()
		body := map[string]any{"fiscalYearId": fy, "items": items}
		if len(remove) > 0 {
			body["remove"] = remove
		}
		call(c, want, "PUT", "/accounting/budget/sources", body)
	}
	// 予算の一覧から、名前の財源の id を探す
	sourceID := func(name string) string {
		t.Helper()
		for _, raw := range call(acct, http.StatusOK, "GET", "/accounting/budget"+q, nil)["sources"].([]any) {
			s := raw.(map[string]any)
			if s["name"] == name {
				return s["source"].(string)
			}
		}
		t.Fatalf("財源 %q が予算にない", name)
		return ""
	}

	// 総額をまとめて決める（学生会の委員会費と予備費、後援会援助金）。部長・一般の人は決められない
	defaults := []any{
		map[string]any{"source": "committee_fee", "totalYen": 1800000},
		map[string]any{"source": "reserve", "totalYen": 300000},
		map[string]any{"source": "sponsor_aid", "totalYen": 350000},
	}
	setSources(head, http.StatusForbidden, defaults)
	setSources(member, http.StatusForbidden, defaults)
	setSources(acct, http.StatusNoContent, defaults)

	// 既定の3つに名前は付けられない。任意の財源の名前は、空・50 文字超・既定の名前と同じ・重なりはだめ
	setSources(acct, http.StatusBadRequest, []any{map[string]any{"source": "reserve", "name": "予備", "totalYen": 1}})
	setSources(acct, http.StatusBadRequest, []any{map[string]any{"name": "  ", "totalYen": 1}})
	setSources(acct, http.StatusBadRequest, []any{map[string]any{"name": strings.Repeat("あ", 51), "totalYen": 1}})
	setSources(acct, http.StatusBadRequest, []any{map[string]any{"name": "委員会費", "totalYen": 1}})
	setSources(acct, http.StatusNoContent, []any{map[string]any{"name": "協賛", "totalYen": 200000}})
	setSources(acct, http.StatusBadRequest, []any{map[string]any{"name": "協賛", "totalYen": 1}}) // 作ったばかりの名前と重なる
	// 既定の3つは消せない
	setSources(acct, http.StatusBadRequest, nil, "reserve")

	kyosan := sourceID("協賛")
	// 配当（協賛から企画部へ）
	call(acct, http.StatusCreated, "POST", "/accounting/budget/allocations", map[string]any{"fiscalYearId": fy, "source": kyosan, "deptId": planning, "amountYen": 100000, "reason": "協賛金の割当"})

	// 配った額（10万）を下回る総額は 409。同じ要求の委員会費も変わらない（全体が戻る）
	setSources(acct, http.StatusConflict, []any{
		map[string]any{"source": "committee_fee", "totalYen": 1},
		map[string]any{"source": kyosan, "totalYen": 50000},
	})
	bud := call(acct, http.StatusOK, "GET", "/accounting/budget"+q, nil)
	for _, raw := range bud["sources"].([]any) {
		s := raw.(map[string]any)
		if s["source"] == "committee_fee" && s["totalYen"] != float64(1800000) {
			t.Fatalf("409 のあとで委員会費が変わっている: %v", s["totalYen"])
		}
	}

	// 領収書: 協賛の財源で登録し、提出（登録した本人）、確定（ほかの人）
	receipt := map[string]any{"fiscalYearId": fy, "source": kyosan, "deptId": planning, "payerPersonId": headID,
		"payee": "協賛先商店", "purchasedOn": "2026-10-02", "paymentKind": "advance", "amountYen": 3000, "originalKind": "paper", "paperReceived": true,
		"fileId": acctPDF, "lines": []any{
			map[string]any{"kind": "item", "name": "紙コップ", "quantity": "2", "unitPriceYen": 1000, "amountYen": 2000},
			map[string]any{"kind": "shipping", "name": "送料", "amountYen": 1000},
		}}
	rid := call(acct, http.StatusCreated, "POST", "/accounting/receipts", receipt)["id"].(string)
	call(acct, http.StatusOK, "POST", "/accounting/receipts/"+rid+"/submit"+q, nil)
	if c := call(admin, http.StatusOK, "POST", "/accounting/receipts/"+rid+"/confirm"+q, nil); c["receiptNo"] != float64(1) {
		t.Fatalf("確定の番号: %v", c)
	}

	// 予算に名前と使った額が出る。決算にも出る
	for _, raw := range call(acct, http.StatusOK, "GET", "/accounting/budget"+q, nil)["sources"].([]any) {
		s := raw.(map[string]any)
		if s["source"] == kyosan && (s["name"] != "協賛" || s["totalYen"] != float64(200000)) {
			t.Fatalf("予算の協賛の行が違う: %v", s)
		}
	}
	closing := call(acct, http.StatusOK, "GET", "/accounting/closing"+q, nil)
	found := false
	for _, raw := range closing["sources"].([]any) {
		s := raw.(map[string]any)
		if s["source"] == kyosan {
			found = true
			if s["label"] != "協賛" || s["actualYen"] != float64(3000) {
				t.Fatalf("決算の協賛の行が違う: %v", s)
			}
		}
	}
	if !found {
		t.Fatalf("決算に協賛がない: %v", closing["sources"])
	}

	// 使っている財源は消せない
	setSources(acct, http.StatusConflict, nil, kyosan)

	// ほかの年度の財源は使えない（配当・領収書・融通の依頼）
	call(acct, http.StatusBadRequest, "POST", "/accounting/budget/allocations", map[string]any{"fiscalYearId": fy2, "source": kyosan, "deptId": planning, "amountYen": 1})
	call(acct, http.StatusBadRequest, "POST", "/accounting/receipts", map[string]any{"fiscalYearId": fy2, "source": kyosan, "deptId": planning, "payerPersonId": headID,
		"paymentKind": "advance", "amountYen": 0, "originalKind": "pdf", "fileId": acctPDF})
	call(acct, http.StatusBadRequest, "POST", "/accounting/budget/transfer-requests", map[string]any{"fiscalYearId": fy2, "source": kyosan, "fromDeptId": planning, "toDeptId": pr, "amountYen": 1})

	// 使っていない財源は消せる。消すと予算から出る
	setSources(acct, http.StatusNoContent, []any{map[string]any{"name": "広告", "totalYen": 10000}})
	ad := sourceID("広告")
	// 消すのと同じ保存で、同じ名前の財源を作り直せる
	setSources(acct, http.StatusNoContent, []any{map[string]any{"name": "広告", "totalYen": 20000}}, ad)
	if again := sourceID("広告"); again == ad {
		t.Fatalf("作り直した財源の id が前と同じ: %s", again)
	} else {
		ad = again
	}
	setSources(acct, http.StatusNoContent, nil, ad)
	for _, raw := range call(acct, http.StatusOK, "GET", "/accounting/budget"+q, nil)["sources"].([]any) {
		if raw.(map[string]any)["name"] == "広告" {
			t.Fatalf("消した財源が予算に残っている")
		}
	}

	// 権限の一覧（領収書を登録する人なら、一般の人でも名前を読める）
	me := call(member, http.StatusOK, "GET", "/accounting/me?fiscalYearId="+fy.String(), nil)
	names := map[string]string{}
	for _, raw := range me["sources"].([]any) {
		s := raw.(map[string]any)
		names[s["source"].(string)] = s["name"].(string)
	}
	if names["committee_fee"] != "委員会費" || names["sponsor_aid"] != "後援会援助金" || names[kyosan] != "協賛" {
		t.Fatalf("/accounting/me の財源の名前が違う: %v", me["sources"])
	}
}
