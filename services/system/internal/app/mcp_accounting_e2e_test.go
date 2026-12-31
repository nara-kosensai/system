package app_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCP から領収書の下書きを作り、PDF を付けて提出まで通す（管理者として）。
func TestMCPAccountingReceiptE2E(t *testing.T) {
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
	fy, dept := uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9405, '今年度', true)`, fy)
	exec(`INSERT INTO department (id, name) VALUES ($1, '企画部')`, dept)

	admin := newClient(t, ts)
	if res, _ := admin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "admin@example.test"}); res.StatusCode != 200 {
		t.Fatalf("dev-login: %d", res.StatusCode)
	}

	// PDF を HTTP の API で送る（MCP は JSON だけ。添付は画面か API で行う）
	up := wsCall(t, admin, "POST", "/api/v1/files", nil, map[string]any{"name": "receipt.pdf",
		"contentBase64": base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 e2e"))})
	if up.status != http.StatusCreated {
		t.Fatalf("PDF の送信: %d %s", up.status, up.body)
	}
	var upl struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(up.body, &upl)

	// OAuth の許可と交換
	const redirect = "http://localhost:53683/callback"
	verifier, challenge := pkcePair(t)
	code, status, _ := mcpAuthorize(t, admin, redirect, challenge)
	if status != 201 {
		t.Fatalf("許可: %d", status)
	}
	st, m, _ := tokenForm(t, ts, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier},
		"redirect_uri": {redirect}, "client_id": {"kos-mcp"}, "resource": {mcpResource}})
	if st != 200 {
		t.Fatalf("交換: %d %v", st, m)
	}
	cs := mcpSession(t, ts, m["access_token"].(string))

	// 道具の一覧: 下書きの作成は見え、提出・確定は見えない
	if txt, isErr := callText(t, cs, "kos_find_operations", map[string]any{"query": "領収書"}); isErr || !strings.Contains(strings.ToLower(txt), "createaccountingreceipt") {
		t.Fatalf("下書きの作成が見つからない: %v %s", isErr, txt)
	}
	// 幹部・管理者は、本人の役割の範囲で、提出・確定の道具も見える（API の権限の確認は同じ）
	if txt, _ := callText(t, cs, "kos_find_operations", map[string]any{"query": "submitAccountingReceipt"}); !strings.Contains(strings.ToLower(txt), "submitaccountingreceipt") {
		t.Fatalf("管理者の一覧に提出が出ない: %s", txt)
	}

	// 下書きを作る（PDF を付けて）
	draft := map[string]any{
		"fiscalYearId": fy.String(), "deptId": dept.String(), "source": "committee_fee",
		"paymentKind": "advance", "originalKind": "pdf", "fileId": upl.ID,
		"payee": "テスト文具店", "purchasedOn": "2026-12-20", "amountYen": 1200, "addressee": "学生会",
		"lines": []map[string]any{{"seq": 1, "kind": "item", "name": "ノート", "quantity": "2", "unitPriceYen": 600, "amountYen": 1200}},
	}
	txt, isErr := callText(t, cs, "kos_write", map[string]any{"operationId": "createAccountingReceipt", "body": draft})
	if isErr {
		t.Fatalf("下書きの作成: %s", txt)
	}
	var created struct {
		ID string `json:"id"`
	}
	if json.Unmarshal([]byte(strings.SplitN(txt, "\n", 2)[0]), &created) != nil || created.ID == "" {
		t.Fatalf("下書きの番号が返らない: %s", txt)
	}
	if strings.Contains(txt, "既にあります") {
		t.Fatalf("最初の下書きに二重登録の注意が出た: %s", txt)
	}

	// 同じ領収書をもう一度作ると、既にある領収書のリンクが返る（PDF は別のものにする）
	up2 := wsCall(t, admin, "POST", "/api/v1/files", nil, map[string]any{"name": "again.pdf",
		"contentBase64": base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 again"))})
	var upl2 struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(up2.body, &upl2)
	draft["fileId"] = upl2.ID
	dup, isErr := callText(t, cs, "kos_write", map[string]any{"operationId": "createAccountingReceipt", "body": draft})
	if isErr || !strings.Contains(dup, "既にあります") || !strings.Contains(dup, "/accounting/receipts/"+created.ID) {
		t.Fatalf("二重登録の注意が、既存の領収書のリンクと一緒に出ない: %v %s", isErr, dup)
	}

	// 画面と同じ読み取りで、下書きの中身を確かめる
	if got, isErr := callText(t, cs, "kos_read", map[string]any{"operationId": "getAccountingReceipt", "path": map[string]any{"id": created.ID}, "query": map[string]any{"fiscalYearId": fy.String()}}); isErr || !strings.Contains(got, "テスト文具店") {
		t.Fatalf("下書きの読み取り: %v %s", isErr, got)
	}

	// 提出は HTTP の API で（画面の操作と同じ。PDF が付いているので通る）
	sub := wsCall(t, admin, "POST", "/api/v1/accounting/receipts/"+created.ID+"/submit?fiscalYearId="+fy.String(), nil, nil)
	if sub.status != http.StatusOK && sub.status != http.StatusNoContent {
		t.Fatalf("提出: %d %s", sub.status, sub.body)
	}
	if got, _ := callText(t, cs, "kos_read", map[string]any{"operationId": "getAccountingReceipt", "path": map[string]any{"id": created.ID}, "query": map[string]any{"fiscalYearId": fy.String()}}); !strings.Contains(got, "submitted") {
		t.Fatalf("提出のあとの状態が確認待ちでない: %s", got)
	}
}

// PDF なしの下書きを MCP で作り、提出は拒まれ、画面と同じく下書きに PDF を付けてから提出できる。
func TestMCPAccountingReceiptNoPDFFlow(t *testing.T) {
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
	fy, dept := uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9406, '今年度', true)`, fy)
	exec(`INSERT INTO department (id, name) VALUES ($1, '企画部')`, dept)

	admin := newClient(t, ts)
	if res, _ := admin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "admin@example.test"}); res.StatusCode != 200 {
		t.Fatalf("dev-login: %d", res.StatusCode)
	}
	const redirect = "http://localhost:53684/callback"
	verifier, challenge := pkcePair(t)
	code, status, _ := mcpAuthorize(t, admin, redirect, challenge)
	if status != 201 {
		t.Fatalf("許可: %d", status)
	}
	st, m, _ := tokenForm(t, ts, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier},
		"redirect_uri": {redirect}, "client_id": {"kos-mcp"}, "resource": {mcpResource}})
	if st != 200 {
		t.Fatalf("交換: %d %v", st, m)
	}
	cs := mcpSession(t, ts, m["access_token"].(string))

	// PDF なしの下書き（紹介ページの流れ）
	draft := map[string]any{
		"fiscalYearId": fy.String(), "deptId": dept.String(), "source": "committee_fee",
		"paymentKind": "advance", "originalKind": "pdf",
		"payee": "PDF なし文具店", "purchasedOn": "2026-12-21", "amountYen": 800,
		"lines": []map[string]any{{"seq": 1, "kind": "item", "name": "ペン", "quantity": "2", "unitPriceYen": 400, "amountYen": 800}},
	}
	txt, isErr := callText(t, cs, "kos_write", map[string]any{"operationId": "createAccountingReceipt", "body": draft})
	if isErr {
		t.Fatalf("PDF なしの下書きの作成: %s", txt)
	}
	var created struct {
		ID string `json:"id"`
	}
	if json.Unmarshal([]byte(strings.SplitN(txt, "\n", 2)[0]), &created) != nil || created.ID == "" {
		t.Fatalf("下書きの番号が返らない: %s", txt)
	}
	fyQ := map[string]any{"fiscalYearId": fy.String()}

	// PDF がないので提出は拒まれる
	if sub := wsCall(t, admin, "POST", "/api/v1/accounting/receipts/"+created.ID+"/submit?fiscalYearId="+fy.String(), nil, nil); sub.status == http.StatusOK || sub.status == http.StatusNoContent {
		t.Fatalf("PDF のない下書きが提出できた: %d %s", sub.status, sub.body)
	}

	// 画面と同じく、下書きに PDF を付けて保存する（PUT の本文は全部入れる）
	up := wsCall(t, admin, "POST", "/api/v1/files", nil, map[string]any{"name": "later.pdf",
		"contentBase64": base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 later"))})
	var upl struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(up.body, &upl)
	withPDF := map[string]any{}
	for k, v := range draft {
		withPDF[k] = v
	}
	withPDF["fileId"] = upl.ID
	if put := wsCall(t, admin, "PUT", "/api/v1/accounting/receipts/"+created.ID+"?fiscalYearId="+fy.String(), nil, withPDF); put.status != http.StatusNoContent && put.status != http.StatusOK {
		t.Fatalf("PDF を付けて保存: %d %s", put.status, put.body)
	}

	// 付けたあとは提出できる
	if sub := wsCall(t, admin, "POST", "/api/v1/accounting/receipts/"+created.ID+"/submit?fiscalYearId="+fy.String(), nil, nil); sub.status != http.StatusOK && sub.status != http.StatusNoContent {
		t.Fatalf("PDF を付けたあとの提出: %d %s", sub.status, sub.body)
	}
	if got, _ := callText(t, cs, "kos_read", map[string]any{"operationId": "getAccountingReceipt", "path": map[string]any{"id": created.ID}, "query": fyQ}); !strings.Contains(got, "submitted") {
		t.Fatalf("提出のあとの状態: %s", got)
	}
}

// 幹部（委員長）は MCP を使え、管理者だけの操作は拒まれる。幹部でなくなると、使えなくなる。
func TestMCPExecutiveAccess(t *testing.T) {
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
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('chair@example.test', '委員長', now() - interval '1 hour')`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('member@example.test', '部員', now() - interval '1 hour')`)
	fy, dept := uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9407, '今年度', true)`, fy)
	exec(`INSERT INTO department (id, name) VALUES ($1, '企画部')`, dept)
	exec(`INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position)
SELECT gen_random_uuid(), id, $1, $2, 'chair' FROM person WHERE email = 'chair@example.test'`, fy, dept)

	login := func(email string) *client {
		c := newClient(t, ts)
		if res, _ := c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": email}); res.StatusCode != 200 {
			t.Fatalf("dev-login %s: %d", email, res.StatusCode)
		}
		return c
	}
	chair, member := login("chair@example.test"), login("member@example.test")
	const redirect = "http://localhost:53685/callback"

	// 幹部でない人は許可できない
	if _, status, _ := mcpAuthorize(t, member, redirect, mustChallenge(t)); status != 403 {
		t.Fatalf("幹部でない人の許可: %d", status)
	}

	// 幹部は許可でき、一覧が使える。管理者だけの操作は拒まれる
	verifier, challenge := pkcePair(t)
	code, status, _ := mcpAuthorize(t, chair, redirect, challenge)
	if status != 201 {
		t.Fatalf("幹部の許可: %d", status)
	}
	st, m, _ := tokenForm(t, ts, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier},
		"redirect_uri": {redirect}, "client_id": {"kos-mcp"}, "resource": {mcpResource}})
	if st != 200 {
		t.Fatalf("幹部の交換: %d %v", st, m)
	}
	access := m["access_token"].(string)
	cs := mcpSession(t, ts, access)
	if txt, isErr := callText(t, cs, "kos_find_operations", map[string]any{"query": "領収書"}); isErr || !strings.Contains(strings.ToLower(txt), "createaccountingreceipt") {
		t.Fatalf("幹部の一覧: %v %s", isErr, txt)
	}
	// 幹部は、KOS の URL（接続の一覧の serverUrl）を見られる
	if r := wsCall(t, chair, "GET", "/api/v1/mcp/connections", nil, nil); r.status != 200 || !strings.Contains(string(r.body), "serverUrl") {
		t.Fatalf("幹部が URL を見られない: %d %s", r.status, r.body)
	}
	// 幹部でない人は、接続を許可できない（一覧は本人の接続だけで、ここでは空）
	if _, isErr := callText(t, cs, "kos_write", map[string]any{"operationId": "createFiscalYear", "body": map[string]any{"number": 2098}}); !isErr {
		t.Fatalf("幹部が管理者だけの操作を呼べた")
	}

	// 幹部でなくなると、同じ接続は使えなくなる
	exec(`DELETE FROM staff_assignment WHERE position = 'chair'`)
	if mcpStatus(t, ts, access) == 200 {
		t.Fatalf("幹部でなくなったのに、接続が使える")
	}
}

// mustChallenge は、許可の確かめのための使い捨ての challenge を返す。
func mustChallenge(t *testing.T) string {
	t.Helper()
	_, c := pkcePair(t)
	return c
}

// 幹部のうち、会計の担当の人だけが、MCP で確定・差し戻しをできる（画面と同じ判定）。
func TestMCPExecutiveAccountingRoles(t *testing.T) {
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
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('staffchair@example.test', '委員長・会計', now() - interval '1 hour')`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('chaironly@example.test', '副委員長', now() - interval '1 hour')`)
	fy, dept := uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9408, '今年度', true)`, fy)
	exec(`INSERT INTO department (id, name) VALUES ($1, '企画部')`, dept)
	for _, email := range []string{"staffchair@example.test", "chaironly@example.test"} {
		exec(`INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position)
SELECT gen_random_uuid(), id, $1, $2, 'chair' FROM person WHERE email = $3`, fy, dept, email)
	}
	exec(`INSERT INTO accounting_staff (fiscal_year_id, person_id) SELECT $1, id FROM person WHERE email = 'staffchair@example.test'`, fy)

	const redirect = "http://localhost:53686/callback"
	connect := func(email string) (*client, *mcp.ClientSession) {
		c := newClient(t, ts)
		if res, _ := c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": email}); res.StatusCode != 200 {
			t.Fatalf("dev-login %s: %d", email, res.StatusCode)
		}
		verifier, challenge := pkcePair(t)
		code, status, _ := mcpAuthorize(t, c, redirect, challenge)
		if status != 201 {
			t.Fatalf("%s の許可: %d", email, status)
		}
		st, m, _ := tokenForm(t, ts, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier},
			"redirect_uri": {redirect}, "client_id": {"kos-mcp"}, "resource": {mcpResource}})
		if st != 200 {
			t.Fatalf("%s の交換: %d %v", email, st, m)
		}
		return c, mcpSession(t, ts, m["access_token"].(string))
	}
	admin, adminMCP := connect("admin@example.test")
	_, staff := connect("staffchair@example.test")
	_, plain := connect("chaironly@example.test")

	// 管理者が、2件の領収書を PDF を付けて提出する（登録した人とは別の人が確定・差し戻しする）
	submit := func(n int) string {
		t.Helper()
		up := wsCall(t, admin, "POST", "/api/v1/files", nil, map[string]any{"name": "r.pdf",
			"contentBase64": base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 role test " + strconv.Itoa(n)))})
		var upl struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(up.body, &upl)
		draft := map[string]any{
			"fiscalYearId": fy.String(), "deptId": dept.String(), "source": "committee_fee",
			"paymentKind": "advance", "originalKind": "pdf", "fileId": upl.ID,
			"payee": "役割店" + strconv.Itoa(n), "purchasedOn": "2026-12-2" + strconv.Itoa(n), "amountYen": 500, "addressee": "学生会",
			"lines": []map[string]any{{"seq": 1, "kind": "item", "name": "紙", "quantity": "1", "unitPriceYen": 500, "amountYen": 500}},
		}
		txt, isErr := callText(t, adminMCP, "kos_write", map[string]any{"operationId": "createAccountingReceipt", "body": draft})
		var created struct {
			ID string `json:"id"`
		}
		if isErr || json.Unmarshal([]byte(strings.SplitN(txt, "\n", 2)[0]), &created) != nil || created.ID == "" {
			t.Fatalf("下書き: %s", txt)
		}
		if sub := wsCall(t, admin, "POST", "/api/v1/accounting/receipts/"+created.ID+"/submit?fiscalYearId="+fy.String(), nil, nil); sub.status != http.StatusOK && sub.status != http.StatusNoContent {
			t.Fatalf("提出: %d %s", sub.status, sub.body)
		}
		return created.ID
	}
	forConfirm, forReturn := submit(1), submit(2)

	// 予算を置く（残りが足りないと確定できない）
	if r := wsCall(t, admin, "PUT", "/api/v1/accounting/budget/sources/committee_fee", nil, map[string]any{"fiscalYearId": fy, "totalYen": 100000}); r.status != http.StatusNoContent {
		t.Fatalf("財源: %d %s", r.status, r.body)
	}
	if r := wsCall(t, admin, "POST", "/api/v1/accounting/budget/allocations", nil, map[string]any{"fiscalYearId": fy, "source": "committee_fee", "deptId": dept, "amountYen": 50000, "reason": "役割の確かめ"}); r.status != http.StatusCreated {
		t.Fatalf("配当: %d %s", r.status, r.body)
	}

	confirmArgs := func(id string) map[string]any {
		return map[string]any{"operationId": "confirmAccountingReceipt", "path": map[string]any{"id": id}, "query": map[string]any{"fiscalYearId": fy.String()}}
	}
	returnArgs := func(id string) map[string]any {
		return map[string]any{"operationId": "returnAccountingReceipt", "path": map[string]any{"id": id}, "query": map[string]any{"fiscalYearId": fy.String()}, "body": map[string]any{"reason": "確かめ"}}
	}

	// 会計の担当でない幹部は、画面と同じく拒まれる
	if txt, _ := callText(t, plain, "kos_write", confirmArgs(forConfirm)); !strings.Contains(txt, "状態 403") {
		t.Fatalf("会計の担当でない幹部の確定が拒まれない: %s", txt)
	}
	if txt, _ := callText(t, plain, "kos_write", returnArgs(forReturn)); !strings.Contains(txt, "状態 403") {
		t.Fatalf("会計の担当でない幹部の差し戻しが拒まれない: %s", txt)
	}

	// 会計の担当の幹部は、MCP で差し戻しと確定ができる
	if txt, isErr := callText(t, staff, "kos_write", returnArgs(forReturn)); isErr {
		t.Fatalf("会計の担当の幹部の差し戻し: %s", txt)
	}
	if got, _ := callText(t, staff, "kos_read", map[string]any{"operationId": "getAccountingReceipt", "path": map[string]any{"id": forReturn}, "query": map[string]any{"fiscalYearId": fy.String()}}); !strings.Contains(got, "returned") {
		t.Fatalf("差し戻し後の状態が returned でない: %s", got)
	}
	if txt, isErr := callText(t, staff, "kos_write", confirmArgs(forConfirm)); isErr {
		t.Fatalf("会計の担当の幹部の確定: %s", txt)
	}
	if got, _ := callText(t, staff, "kos_read", map[string]any{"operationId": "getAccountingReceipt", "path": map[string]any{"id": forConfirm}, "query": map[string]any{"fiscalYearId": fy.String()}}); !strings.Contains(got, "confirmed") {
		t.Fatalf("確定後の状態が confirmed でない: %s", got)
	}

	// 提出の候補は、会計の担当だけ MCP からも見られる（画面と同じ）
	cands := map[string]any{"operationId": "listAccountingSubmissionCandidates", "query": map[string]any{"fiscalYearId": fy.String()}}
	if txt, _ := callText(t, plain, "kos_read", cands); !strings.Contains(txt, "状態 403") {
		t.Fatalf("会計の担当でない幹部が提出の候補を見られた: %s", txt)
	}
	if txt, isErr := callText(t, staff, "kos_read", cands); isErr || strings.Contains(txt, "状態 403") {
		t.Fatalf("会計の担当の幹部が提出の候補を見られない: %s", txt)
	}

	// PDF で返す操作は、MCP の道具の一覧に出ない（呼ぶと使えないと返る）
	if txt, isErr := callText(t, staff, "kos_read", map[string]any{"operationId": "getAccountingReceiptPdf", "path": map[string]any{"id": forConfirm}, "query": map[string]any{"fiscalYearId": fy.String()}}); !isErr {
		t.Fatalf("PDF の操作が MCP で呼べてしまう: %s", txt)
	}
}
