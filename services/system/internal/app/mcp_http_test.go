package app_test

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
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

const mcpResource = "http://localhost:3001/mcp"

// pkcePair は code_verifier と、その S256 の code_challenge を作る。
func pkcePair(t *testing.T) (string, string) {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	v := base64.RawURLEncoding.EncodeToString(b)
	h := sha256.Sum256([]byte(v))
	return v, base64.RawURLEncoding.EncodeToString(h[:])
}

// mcpAuthorize は管理者として接続を許可し、戻り先の URL の認可コードを返す（status と本文も返す）。
func mcpAuthorize(t *testing.T, c *client, redirect, challenge string) (string, int, []byte) {
	t.Helper()
	r := wsCall(t, c, "POST", "/api/v1/mcp/connections", nil, map[string]any{"responseType": "code", "clientId": "kos-mcp",
		"redirectUri": redirect, "codeChallenge": challenge, "codeChallengeMethod": "S256", "state": "st1", "resource": mcpResource})
	if r.status != 201 {
		return "", r.status, r.body
	}
	var m struct {
		RedirectURL string `json:"redirectUrl"`
	}
	if err := json.Unmarshal(r.body, &m); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(m.RedirectURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Scheme+"://"+u.Host+u.Path != redirect || q.Get("state") != "st1" || q.Get("iss") != "http://localhost:3001" {
		t.Fatalf("戻り先の URL: %s", m.RedirectURL)
	}
	return q.Get("code"), 201, nil
}

// tokenForm は /oauth/token に送る（status と本文）。
func tokenForm(t *testing.T, ts *httptest.Server, form url.Values) (int, map[string]any, http.Header) {
	t.Helper()
	res, err := http.Post(ts.URL+"/oauth/token", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return res.StatusCode, m, res.Header
}

// bearer は MCP の要求に Bearer を付ける。
type bearer struct{ tok string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r2 := r.Clone(r.Context())
	r2.Header.Set("Authorization", "Bearer "+b.tok)
	return http.DefaultTransport.RoundTrip(r2)
}

// mcpSession は、トークンで MCP のクライアントをつなぐ（SDK のクライアント）。
func mcpSession(t *testing.T, ts *httptest.Server, tok string) *mcp.ClientSession {
	t.Helper()
	cl := mcp.NewClient(&mcp.Implementation{Name: "kos-test", Version: "0"}, nil)
	transport := &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp", HTTPClient: &http.Client{Transport: bearer{tok}}}
	cs, err := cl.Connect(t.Context(), transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// callText は道具を呼び、本文と IsError を返す。
func callText(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String(), res.IsError
}

// mcpStatus は /mcp を直接叩いたときの状態（トークンの有効性を見る）。
func mcpStatus(t *testing.T, ts *httptest.Server, tok string) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", bytes.NewReader([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode
}

// TestMCPHTTP は AI アプリ（MCP）の口を、HTTP で通して確かめる（SPEC-24）。
// 許可 → 交換 → /mcp の道具 → 更新と使い回し → 停止・権限・取り消し の順。
func TestMCPHTTP(t *testing.T) {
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
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin2@example.test', '管理者二', true)`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('member@example.test', '部員', now() - interval '1 hour')`)
	login := func(email string) *client {
		c := newClient(t, ts)
		if res, _ := c.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": email}); res.StatusCode != 200 {
			t.Fatalf("dev-login %s: %d", email, res.StatusCode)
		}
		return c
	}
	admin, admin2, member := login("admin@example.test"), login("admin2@example.test"), login("member@example.test")
	personOf := func(email string) string {
		t.Helper()
		var id uuid.UUID
		if err := pool.QueryRow(t.Context(), `SELECT id FROM person WHERE email = $1`, email).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id.String()
	}
	const redirect = "http://localhost:53682/callback"

	t.Run("発見と登録", func(t *testing.T) {
		res, err := http.Get(ts.URL + "/.well-known/oauth-protected-resource/mcp")
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("protected resource: %v %v", res, err)
		}
		var pr map[string]any
		_ = json.NewDecoder(res.Body).Decode(&pr)
		res.Body.Close()
		if pr["resource"] != mcpResource || pr["authorization_servers"].([]any)[0] != "http://localhost:3001" {
			t.Fatalf("protected resource metadata: %v", pr)
		}
		res, _ = http.Get(ts.URL + "/.well-known/oauth-authorization-server")
		var as map[string]any
		_ = json.NewDecoder(res.Body).Decode(&as)
		res.Body.Close()
		if as["token_endpoint"] != "http://localhost:3001/oauth/token" || as["code_challenge_methods_supported"].([]any)[0] != "S256" {
			t.Fatalf("authorization server metadata: %v", as)
		}
		body, _ := json.Marshal(map[string]any{"redirect_uris": []string{redirect}})
		res, _ = http.Post(ts.URL+"/oauth/register", "application/json", bytes.NewReader(body))
		var reg map[string]any
		_ = json.NewDecoder(res.Body).Decode(&reg)
		res.Body.Close()
		if res.StatusCode != 201 || reg["client_id"] != "kos-mcp" {
			t.Fatalf("登録: %d %v", res.StatusCode, reg)
		}
		for _, bad := range []string{"https://evil.example/callback", "http://localhost.evil.com/callback"} {
			body, _ := json.Marshal(map[string]any{"redirect_uris": []string{bad}})
			res, _ = http.Post(ts.URL+"/oauth/register", "application/json", bytes.NewReader(body))
			res.Body.Close()
			if res.StatusCode != 400 {
				t.Fatalf("許さない戻り先の登録: %d（%s）", res.StatusCode, bad)
			}
		}
	})

	t.Run("許可は管理者だけ・戻り先は検める", func(t *testing.T) {
		_, challenge := pkcePair(t)
		if _, status, _ := mcpAuthorize(t, member, redirect, challenge); status != 403 {
			t.Fatalf("管理者でない人の許可: %d", status)
		}
		_, status, body := mcpAuthorize(t, admin, "https://evil.example/callback", challenge)
		if status != 400 || !strings.Contains(string(body), "invalid-mcp-request") {
			t.Fatalf("許さない戻り先: %d %s", status, body)
		}
	})

	var access, refresh string
	t.Run("交換は一度だけ・PKCE と戻り先を検める", func(t *testing.T) {
		verifier, challenge := pkcePair(t)
		code, status, _ := mcpAuthorize(t, admin, redirect, challenge)
		if status != 201 {
			t.Fatalf("許可: %d", status)
		}
		// 違う verifier。コードは使用済みになる
		if st, m, _ := tokenForm(t, ts, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier + "x"},
			"redirect_uri": {redirect}, "client_id": {"kos-mcp"}, "resource": {mcpResource}}); st != 400 || m["error"] != "invalid_grant" {
			t.Fatalf("PKCE 違い: %d %v", st, m)
		}
		if st, m, _ := tokenForm(t, ts, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier},
			"redirect_uri": {redirect}, "client_id": {"kos-mcp"}}); st != 400 || m["error"] != "invalid_grant" {
			t.Fatalf("使用済みのコード: %d %v", st, m)
		}
		// 戻り先の違い
		code, _, _ = mcpAuthorize(t, admin, redirect, challenge)
		if st, m, _ := tokenForm(t, ts, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier},
			"redirect_uri": {"http://localhost:1/callback"}, "client_id": {"kos-mcp"}}); st != 400 || m["error"] != "invalid_grant" {
			t.Fatalf("戻り先の違い: %d %v", st, m)
		}
		// 正しい交換
		code, _, _ = mcpAuthorize(t, admin, redirect, challenge)
		st, m, h := tokenForm(t, ts, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier},
			"redirect_uri": {redirect}, "client_id": {"kos-mcp"}, "resource": {mcpResource}})
		if st != 200 || m["token_type"] != "Bearer" || m["expires_in"].(float64) < 3590 || h.Get("Cache-Control") != "no-store" {
			t.Fatalf("交換: %d %v", st, m)
		}
		access, refresh = m["access_token"].(string), m["refresh_token"].(string)
		if st, _, _ := tokenForm(t, ts, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier},
			"redirect_uri": {redirect}, "client_id": {"kos-mcp"}}); st != 400 {
			t.Fatalf("二度目の交換: %d", st)
		}
		if st, m, _ := tokenForm(t, ts, url.Values{"grant_type": {"password"}}); st != 400 || m["error"] != "unsupported_grant_type" {
			t.Fatalf("未対応の種類: %d %v", st, m)
		}
	})

	t.Run("道具（探す・読む・書く・書けない操作）", func(t *testing.T) {
		if st := mcpStatus(t, ts, ""); st != 401 {
			t.Fatalf("トークンなし: %d", st)
		}
		res, err := http.Post(ts.URL+"/mcp", "application/json", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if !strings.Contains(res.Header.Get("WWW-Authenticate"), "resource_metadata=") {
			t.Fatalf("WWW-Authenticate: %q", res.Header.Get("WWW-Authenticate"))
		}
		cs := mcpSession(t, ts, access)
		tools, err := cs.ListTools(t.Context(), nil)
		// 四つの道具（探す・読む・書く・見る）と、領収書の PDF を付ける二つ
		if err != nil || len(tools.Tools) != 6 {
			t.Fatalf("tools/list: %v %d", err, len(tools.Tools))
		}
		if txt, isErr := callText(t, cs, "kos_find_operations", map[string]any{"query": "年度"}); isErr || !strings.Contains(txt, "createFiscalYear") {
			if !strings.Contains(txt, "CreateFiscalYear") {
				t.Fatalf("探す: %v %s", isErr, txt)
			}
		}
		if txt, isErr := callText(t, cs, "kos_describe_operation", map[string]any{"operationId": "createFiscalYear"}); isErr || !strings.Contains(txt, "number") {
			t.Fatalf("詳細: %v %s", isErr, txt)
		}
		if txt, isErr := callText(t, cs, "kos_read", map[string]any{"operationId": "listFiscalYears"}); isErr || !strings.Contains(txt, "[") {
			t.Fatalf("読む: %v %s", isErr, txt)
		}
		if txt, isErr := callText(t, cs, "kos_write", map[string]any{"operationId": "createFiscalYear", "body": map[string]any{"number": 2099}}); isErr {
			t.Fatalf("書く: %s", txt)
		}
		if txt, _ := callText(t, cs, "kos_read", map[string]any{"operationId": "listFiscalYears"}); !strings.Contains(txt, "2099") {
			t.Fatalf("書いた年度が読めない: %s", txt)
		}
		var n int
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_event WHERE action = 'mcp.call' AND resource_id = 'CreateFiscalYear' AND result = 'success'`).Scan(&n); err != nil || n != 1 {
			t.Fatalf("操作履歴 mcp.call: %d %v", n, err)
		}
		// 使えない操作・取り違え
		for _, c := range []struct {
			name string
			args map[string]any
		}{
			{"kos_read", map[string]any{"operationId": "revealBuddycomUser", "path": map[string]any{"id": uuid.New().String()}}},
			{"kos_describe_operation", map[string]any{"operationId": "listMcpConnections"}},
			{"kos_describe_operation", map[string]any{"operationId": "suspendPerson"}},
			{"kos_read", map[string]any{"operationId": "createFiscalYear"}},
			{"kos_write", map[string]any{"operationId": "listFiscalYears"}},
			{"kos_read", map[string]any{"operationId": "listFiscalYears", "query": map[string]any{"nope": "1"}}},
		} {
			if _, isErr := callText(t, cs, c.name, c.args); !isErr {
				t.Fatalf("%s %v は、エラーになるべき", c.name, c.args)
			}
		}
		if txt, _ := callText(t, cs, "kos_read", map[string]any{"operationId": "revealBuddycomUser", "path": map[string]any{"id": uuid.New().String()}}); !strings.Contains(txt, "KOS の画面") {
			t.Fatalf("画面で行う案内: %s", txt)
		}
		// Origin が KOS でも claude.ai でもなければ止める
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Header.Set("Authorization", "Bearer "+access)
		req.Header.Set("Origin", "https://evil.example")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 403 {
			t.Fatalf("知らない Origin: %v %v", res, err)
		}
	})

	t.Run("更新は取り替え・直後は受ける・使い回しは接続ごと失効", func(t *testing.T) {
		st, m, _ := tokenForm(t, ts, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {"kos-mcp"}})
		if st != 200 {
			t.Fatalf("更新: %d %v", st, m)
		}
		r1 := refresh
		refresh, access = m["refresh_token"].(string), m["access_token"].(string)
		// 直後の使い回し（通信の失敗とみなして受ける）
		st, m, _ = tokenForm(t, ts, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {r1}, "client_id": {"kos-mcp"}})
		if st != 200 {
			t.Fatalf("直後の再送: %d %v", st, m)
		}
		prev := refresh
		refresh, access = m["refresh_token"].(string), m["access_token"].(string)
		if mcpStatus(t, ts, access) != 200 {
			t.Fatal("新しいアクセストークンが使えない")
		}
		// 取り替えから1分を過ぎた（DB の時刻を2分前にずらす）
		exec(`UPDATE mcp_connection SET access_expires_at = now() + interval '58 minutes' WHERE access_hash IS NOT NULL AND revoked_at IS NULL AND person_id = $1`, personOf("admin@example.test"))
		if st, m, _ := tokenForm(t, ts, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {prev}, "client_id": {"kos-mcp"}}); st != 400 || m["error"] != "invalid_grant" {
			t.Fatalf("古いものの使い回し: %d %v", st, m)
		}
		// 接続ごと取り消された。今のものも、アクセストークンも使えない
		if st, _, _ := tokenForm(t, ts, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {"kos-mcp"}}); st != 400 {
			t.Fatalf("取り消し後の更新: %d", st)
		}
		if mcpStatus(t, ts, access) != 401 {
			t.Fatal("取り消し後のアクセストークンが使える")
		}
	})

	var admin2Token string
	var admin2Conn string
	t.Run("管理者でなくなる・停止・revoke-sessions・取り消しで、すぐに使えなくなる", func(t *testing.T) {
		verifier, challenge := pkcePair(t)
		code, _, _ := mcpAuthorize(t, admin2, redirect, challenge)
		st, m, _ := tokenForm(t, ts, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier},
			"redirect_uri": {redirect}, "client_id": {"kos-mcp"}})
		if st != 200 {
			t.Fatalf("admin2 の交換: %d", st)
		}
		admin2Token = m["access_token"].(string)
		if mcpStatus(t, ts, admin2Token) != 200 {
			t.Fatal("admin2 が使えない")
		}
		// 他人の接続は取り消せない（404）
		r := wsCall(t, admin2, "GET", "/api/v1/mcp/connections", nil, nil)
		var list struct {
			ServerURL string           `json:"serverUrl"`
			Items     []map[string]any `json:"items"`
		}
		_ = json.Unmarshal(r.body, &list)
		if r.status != 200 || len(list.Items) != 1 || list.ServerURL != mcpResource {
			t.Fatalf("接続の一覧: %d %s", r.status, r.body)
		}
		admin2Conn = list.Items[0]["id"].(string)
		if r := wsCall(t, admin, "DELETE", "/api/v1/mcp/connections/"+admin2Conn, nil, nil); r.status != 404 {
			t.Fatalf("他人の接続の取り消し: %d", r.status)
		}
		// 管理者の解除・停止は、すぐに効く（トークンは有効なまま、要求のたびに確かめる）
		exec(`UPDATE person SET is_admin = false WHERE email = 'admin2@example.test'`)
		if mcpStatus(t, ts, admin2Token) != 401 {
			t.Fatal("管理者でなくなったのに使える")
		}
		exec(`UPDATE person SET is_admin = true WHERE email = 'admin2@example.test'`)
		exec(`UPDATE person SET status = 'suspended' WHERE email = 'admin2@example.test'`)
		if mcpStatus(t, ts, admin2Token) != 401 {
			t.Fatal("停止したのに使える")
		}
		exec(`UPDATE person SET status = 'active' WHERE email = 'admin2@example.test'`)
		if mcpStatus(t, ts, admin2Token) != 200 {
			t.Fatal("戻したのに使えない")
		}
		// セッションの一括の失効（revoke-sessions）で、接続も取り消す
		if r := wsCall(t, admin, "POST", "/api/v1/admin/people/"+personOf("admin2@example.test")+"/revoke-sessions", nil, nil); r.status != 200 {
			t.Fatalf("revoke-sessions: %d %s", r.status, r.body)
		}
		if mcpStatus(t, ts, admin2Token) != 401 {
			t.Fatal("revoke-sessions の後に使える")
		}
	})

	t.Run("自分の接続は取り消せる", func(t *testing.T) {
		verifier, challenge := pkcePair(t)
		code, _, _ := mcpAuthorize(t, admin, redirect, challenge)
		st, m, _ := tokenForm(t, ts, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier},
			"redirect_uri": {redirect}, "client_id": {"kos-mcp"}})
		if st != 200 {
			t.Fatalf("交換: %d", st)
		}
		tok := m["access_token"].(string)
		r := wsCall(t, admin, "GET", "/api/v1/mcp/connections", nil, nil)
		var list struct {
			Items []map[string]any `json:"items"`
		}
		_ = json.Unmarshal(r.body, &list)
		found := ""
		// 新しい順。いちばん新しい localhost の接続が、今の許可
		for _, it := range list.Items {
			if it["app"] == "localhost" {
				found = it["id"].(string)
				break
			}
		}
		if found == "" {
			t.Fatalf("一覧に接続がない: %s", r.body)
		}
		if r := wsCall(t, admin, "DELETE", "/api/v1/mcp/connections/"+found, nil, nil); r.status != 204 {
			t.Fatalf("取り消し: %d", r.status)
		}
		if mcpStatus(t, ts, tok) != 401 {
			t.Fatal("取り消したのに使える")
		}
		var n int
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_event WHERE action = 'mcp.revoke' AND resource_id = $1`, found).Scan(&n); err != nil || n != 1 {
			t.Fatalf("操作履歴 mcp.revoke: %d %v", n, err)
		}
	})
	_ = access
}

// /oauth/token は IP ごとに毎分30回まで（SPEC-24）。31回目は 429。
func TestMCPTokenRateLimit(t *testing.T) {
	srv, _ := goAuthServerSrv(t, false, nil)
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	for i := 1; i <= 31; i++ {
		res, err := http.Post(ts.URL+"/oauth/token", "application/x-www-form-urlencoded", strings.NewReader("grant_type=password"))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		want := 400
		if i == 31 {
			want = 429
		}
		if res.StatusCode != want {
			t.Fatalf("%d 回目: %d（期待 %d）", i, res.StatusCode, want)
		}
		if i == 31 && res.Header.Get("Retry-After") == "" {
			t.Fatal("Retry-After がない")
		}
	}
}
