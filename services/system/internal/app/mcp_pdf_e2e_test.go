package app_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// mcpConnectAs は、人として MCP に接続する（許可から道具の口まで）。
func mcpConnectAs(t *testing.T, ts *httptest.Server, email string) (*client, *mcp.ClientSession) {
	t.Helper()
	const redirect = "http://localhost:53686/callback"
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

// uploadPDFTo は送り先の値に PDF を POST する（Content-Type は application/pdf）。
func uploadPDFTo(t *testing.T, ts *httptest.Server, value string, body []byte, contentType string) (int, map[string]string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/mcp/upload/"+value, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", contentType)
	res, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	var out map[string]string
	_ = json.Unmarshal(raw, &out)
	return res.StatusCode, out
}

// linkValue は、道具の返事から送り先の値を取り出す。
func linkValue(t *testing.T, txt string) string {
	t.Helper()
	i := strings.Index(txt, "/mcp/upload/")
	if i < 0 {
		t.Fatalf("送り先が返事にない: %s", txt)
	}
	rest := txt[i+len("/mcp/upload/"):]
	if j := strings.IndexAny(rest, " \n\""); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

// TestMCPReceiptPDFUploadLink は、一度だけの送り先の道（Gemini CLI・Claude Code）を通す。
func TestMCPReceiptPDFUploadLink(t *testing.T) {
	srv, pool := goAuthServerSrv(t, false, map[string]string{"DB_APP_ROLE": "hr_app"})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('registrar@example.test', '登録の人', now() - interval '1 hour')`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('other@example.test', '別の人', now() - interval '1 hour')`)
	fy, dept := uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9409, '今年度', true)`, fy)
	exec(`INSERT INTO department (id, name) VALUES ($1, '企画部')`, dept)
	for _, email := range []string{"registrar@example.test", "other@example.test"} {
		exec(`INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position)
SELECT gen_random_uuid(), id, $1, $2, 'chair' FROM person WHERE email = $3`, fy, dept, email)
	}
	exec(`INSERT INTO accounting_staff (fiscal_year_id, person_id) SELECT $1, id FROM person WHERE email = 'registrar@example.test'`, fy)

	_, reg := mcpConnectAs(t, ts, "registrar@example.test")
	_, other := mcpConnectAs(t, ts, "other@example.test")

	// 登録の人が、PDF なしで下書きを作る
	txt, isErr := callText(t, reg, "kos_write", map[string]any{"operationId": "createAccountingReceipt", "body": map[string]any{
		"fiscalYearId": fy.String(), "deptId": dept.String(), "source": "committee_fee", "paymentKind": "advance", "originalKind": "pdf",
		"payee": "送り先の店", "purchasedOn": "2026-12-21", "amountYen": 300, "addressee": "学生会",
		"lines": []map[string]any{{"seq": 1, "kind": "item", "name": "紙", "quantity": "1", "unitPriceYen": 300, "amountYen": 300}},
	}})
	var created struct {
		ID string `json:"id"`
	}
	if isErr || json.Unmarshal([]byte(strings.SplitN(txt, "\n", 2)[0]), &created) != nil || created.ID == "" {
		t.Fatalf("下書き: %s", txt)
	}
	fyQ := map[string]any{"fiscalYearId": fy.String()}
	issueArgs := map[string]any{"fiscalYearId": fy.String(), "receiptId": created.ID}

	// 別の人は、この下書きの送り先を作れない
	if txt, isErr := callText(t, other, "kos_issue_receipt_upload_link", issueArgs); !isErr {
		t.Fatalf("別の人が送り先を作れてしまう: %s", txt)
	}

	// 登録の人は送り先を作れる（返事に curl の例と、有効な時間が入る）
	issued, isErr := callText(t, reg, "kos_issue_receipt_upload_link", issueArgs)
	if isErr || !strings.Contains(issued, "curl") || !strings.Contains(issued, "--data-binary") {
		t.Fatalf("送り先の返事: %s", issued)
	}
	value := linkValue(t, issued)

	// PDF でないものは拒まれ、送り先はまだ使える
	if code, _ := uploadPDFTo(t, ts, value, []byte("これは PDF ではない"), "application/pdf"); code != http.StatusUnsupportedMediaType {
		t.Fatalf("PDF でないものが %d で通った", code)
	}
	// 本物の PDF で付く
	pdf := []byte("%PDF-1.4\n1 0 obj << >> endobj\ntrailer << >>\n%%EOF\n")
	code, body := uploadPDFTo(t, ts, value, pdf, "application/pdf")
	if code != http.StatusCreated || body["fileId"] == "" {
		t.Fatalf("PDF の送信: %d %v", code, body)
	}
	if got, _ := callText(t, reg, "kos_read", map[string]any{"operationId": "getAccountingReceipt", "path": map[string]any{"id": created.ID}, "query": fyQ}); !strings.Contains(got, body["fileId"]) {
		t.Fatalf("領収書に PDF が付いていない: %s", got)
	}
	// 一度だけ: 同じ送り先は使えない
	if code, _ := uploadPDFTo(t, ts, value, pdf, "application/pdf"); code != http.StatusNotFound {
		t.Fatalf("使い終わった送り先が %d で通った", code)
	}

	// 期限切れの送り先は使えない
	issued2, _ := callText(t, reg, "kos_issue_receipt_upload_link", issueArgs)
	value2 := linkValue(t, issued2)
	exec(`UPDATE mcp_upload_token SET expires_at = now() - interval '1 minute' WHERE used_at IS NULL`)
	if code, _ := uploadPDFTo(t, ts, value2, pdf, "application/pdf"); code != http.StatusNotFound {
		t.Fatalf("期限切れの送り先が %d で通った", code)
	}

	// 送り先の値をいくら変えても使えない（ハッシュの一致だけで決める）
	if code, _ := uploadPDFTo(t, ts, value2+"x", pdf, "application/pdf"); code != http.StatusNotFound {
		t.Fatalf("違う値が通った: %d", code)
	}

	// 幹部でなくなった人の送り先は使えない（使うときに、もう一度、確かめる）
	issued3, _ := callText(t, reg, "kos_issue_receipt_upload_link", issueArgs)
	value3 := linkValue(t, issued3)
	exec(`DELETE FROM staff_assignment WHERE person_id = (SELECT id FROM person WHERE email = 'registrar@example.test')`)
	if code, _ := uploadPDFTo(t, ts, value3, pdf, "application/pdf"); code != http.StatusForbidden {
		t.Fatalf("幹部でなくなった人の送り先が %d で通った", code)
	}
}

// TestMCPReceiptPDFFromChatGPT は、ChatGPT のファイル渡し（download_url）の道を、取得先を閉じた状態で確かめる。
func TestMCPReceiptPDFFromChatGPT(t *testing.T) {
	cases := []struct {
		name  string
		extra map[string]string
		url   string
		want  string
	}{
		{name: "取得先が未設定なら受け取らない", extra: map[string]string{"DB_APP_ROLE": "hr_app"},
			url: "https://files.example.test/a.pdf", want: "取得先 files.example.test は、このサーバーでは受け取っていません"},
		{name: "許したホストでも、内部の宛先は接続しない", extra: map[string]string{"DB_APP_ROLE": "hr_app", "MCP_FILE_HOSTS": "127.0.0.1"},
			url: "https://127.0.0.1/a.pdf", want: "接続できませんでした"},
		{name: "許していないホストは拒む", extra: map[string]string{"DB_APP_ROLE": "hr_app", "MCP_FILE_HOSTS": "127.0.0.1"},
			url: "https://localhost/a.pdf?k=secret", want: "取得先 localhost は許可されていません"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, pool := goAuthServerSrv(t, false, tc.extra)
			ts := httptest.NewServer(srv.Handler)
			t.Cleanup(ts.Close)
			if _, err := pool.Exec(t.Context(), `INSERT INTO users (email, name, activated_at) VALUES ('gpt@example.test', 'GPT', now() - interval '1 hour')`); err != nil {
				t.Fatal(err)
			}
			fy, dept := uuid.New(), uuid.New()
			if _, err := pool.Exec(t.Context(), `INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9410, '今年度', true)`, fy); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(t.Context(), `INSERT INTO department (id, name) VALUES ($1, '企画部')`, dept); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(t.Context(), `INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position)
SELECT gen_random_uuid(), id, $1, $2, 'chair' FROM person WHERE email = 'gpt@example.test'`, fy, dept); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(t.Context(), `INSERT INTO accounting_staff (fiscal_year_id, person_id) SELECT $1, id FROM person WHERE email = 'gpt@example.test'`, fy); err != nil {
				t.Fatal(err)
			}
			_, cs := mcpConnectAs(t, ts, "gpt@example.test")
			txt, _ := callText(t, cs, "kos_write", map[string]any{"operationId": "createAccountingReceipt", "body": map[string]any{
				"fiscalYearId": fy.String(), "deptId": dept.String(), "source": "committee_fee", "paymentKind": "advance", "originalKind": "pdf",
				"payee": "GPT の店", "purchasedOn": "2026-12-22", "amountYen": 200, "addressee": "学生会",
				"lines": []map[string]any{{"seq": 1, "kind": "item", "name": "紙", "quantity": "1", "unitPriceYen": 200, "amountYen": 200}},
			}})
			var created struct {
				ID string `json:"id"`
			}
			if json.Unmarshal([]byte(strings.SplitN(txt, "\n", 2)[0]), &created) != nil || created.ID == "" {
				t.Fatalf("下書き: %s", txt)
			}
			got, isErr := callText(t, cs, "kos_attach_receipt_pdf", map[string]any{"fiscalYearId": fy.String(), "receiptId": created.ID,
				"file": map[string]any{"download_url": tc.url, "file_id": "file_test"}})
			if !isErr || !strings.Contains(got, tc.want) {
				t.Fatalf("取得の拒み: 期待 %q、返事 %q", tc.want, got)
			}
		})
	}
}

// TestMCPReceiptPDFToolsAreMarked は、ChatGPT が読むファイルの宣言と、道具の一覧を確かめる。
func TestMCPReceiptPDFToolsAreMarked(t *testing.T) {
	srv, pool := goAuthServerSrv(t, false, map[string]string{"DB_APP_ROLE": "hr_app"})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	if _, err := pool.Exec(t.Context(), `INSERT INTO users (email, name, activated_at) VALUES ('tools@example.test', 'ツール', now() - interval '1 hour')`); err != nil {
		t.Fatal(err)
	}
	fy, dept := uuid.New(), uuid.New()
	if _, err := pool.Exec(t.Context(), `INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 9411, '今年度', true)`, fy); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO department (id, name) VALUES ($1, '企画部')`, dept); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position)
SELECT gen_random_uuid(), id, $1, $2, 'chair' FROM person WHERE email = 'tools@example.test'`, fy, dept); err != nil {
		t.Fatal(err)
	}
	_, cs := mcpConnectAs(t, ts, "tools@example.test")
	res, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, tool := range res.Tools {
		found[tool.Name] = true
		if tool.Name == "kos_attach_receipt_pdf" {
			b, _ := json.Marshal(tool.Meta)
			if !strings.Contains(string(b), "openai/fileParams") || !strings.Contains(string(b), `"file"`) {
				t.Fatalf("fileParams の宣言がない: %s", b)
			}
		}
	}
	for _, name := range []string{"kos_issue_receipt_upload_link", "kos_attach_receipt_pdf"} {
		if !found[name] {
			t.Fatalf("道具 %s が一覧にない", name)
		}
	}
}
