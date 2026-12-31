package app_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/services/system/internal/app"
)

// 旧 Hono の buddycom の routes.test.ts・export.test.ts の写し（架空のデータ）。
// 人の旧 ID は 8001〜（管理者・山田・鈴木・学籍番号のない人）。部門は 1（総務部）と 2（模擬店部）。

const bcCSV = "#コマンド,階層ID,ユーザーID,ユーザー表示名,パスワード,組織名,役職名,電話番号,メールアドレス\n" +
	"UPDATE,1,10001,山田 太郎,secret-yamada,総務部,委員長,,I10001@nara.kosen-ac.jp\n" +
	"UPDATE,1,10002,鈴木 花子,secret-suzuki,,,,I99999@nara.kosen-ac.jp\n" +
	"UPDATE,1,10003,未登録の人,secret-unknown,,,,\n" +
	"UPDATE,1,teacher1,先生,secret-teacher,,,,\n"

// bcFixture は利用者と部門を作る。
type bcFixture struct {
	ts      *httptest.Server
	exec    func(sql string, args ...any)
	pool    *pgxpool.Pool
	admin   *client
	yamada  *client
	suzuki  *client
	teacher *client
	anon    *client
}

func bcSetup(t *testing.T) *bcFixture { return bcSetupEnv(t, nil) }

// bcSetupEnv は bcSetup と同じで、環境変数に extra を重ねる。
func bcSetupEnv(t *testing.T, extra map[string]string) *bcFixture {
	t.Helper()
	ts, exec, pool := goAuthServerEnv(t, false, extra)
	exec(`INSERT INTO departments (id, name) VALUES (1, '総務部'), (2, '模擬店部')`)
	exec(`INSERT INTO users (id, email, name, is_admin) VALUES (8001, 'admin@example.test', '管理者', true)`)
	exec(`INSERT INTO users (id, email, name, activated_at) VALUES (8002, 'i10001@nara.kosen-ac.jp', '山田', now() - interval '1 hour')`)
	exec(`INSERT INTO users (id, email, name, activated_at) VALUES (8003, 'i10002@nara.kosen-ac.jp', '鈴木', now() - interval '1 hour')`)
	exec(`INSERT INTO users (id, email, name, activated_at) VALUES (8004, 'ashihara@nara.kosen-ac.jp', '学籍番号なし', now() - interval '1 hour')`)
	exec(`INSERT INTO user_roles (user_id, department_id) VALUES (8002, 1), (8004, 1), (8003, 2)`)
	f := &bcFixture{ts: ts, exec: exec, pool: pool}
	f.admin = newClient(t, ts)
	f.admin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "admin@example.test"})
	f.yamada = newClient(t, ts)
	f.yamada.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "i10001@nara.kosen-ac.jp"})
	f.suzuki = newClient(t, ts)
	f.suzuki.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "i10002@nara.kosen-ac.jp"})
	f.teacher = newClient(t, ts)
	f.teacher.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "ashihara@nara.kosen-ac.jp"})
	f.anon = newClient(t, ts)
	return f
}

// setPeriod は全体の配布期間を、開始・終了で設定する（管理者）。
func (f *bcFixture) setPeriod(t *testing.T, opens, closes time.Time) {
	t.Helper()
	code, v := anyDo(f.admin, "PUT", "/api/admin/buddycom/periods", map[string]any{
		"opensAt": opens.Format(time.RFC3339), "closesAt": closes.Format(time.RFC3339)})
	if code != http.StatusOK {
		t.Fatalf("set period = %d %v", code, v)
	}
}

// 配布期間の共通の値（今の前後）
var (
	bcNow  = time.Now()
	bcOpen = map[string]time.Time{"opens": bcNow.Add(-time.Hour), "closes": bcNow.Add(24 * time.Hour)}
)

// TestBuddycomAccessInGo は、認証の有無と権限（401・403）が旧 Hono と同じことを確かめる。
func TestBuddycomAccessInGo(t *testing.T) {
	f := bcSetup(t)
	routes := []struct{ method, path string }{
		{"POST", "/api/admin/buddycom/preview"}, {"POST", "/api/admin/buddycom/import"},
		{"GET", "/api/admin/buddycom/status"}, {"GET", "/api/admin/buddycom/users/8002"},
		{"PUT", "/api/admin/buddycom/users/8002"}, {"GET", "/api/admin/buddycom/periods"},
		{"PUT", "/api/admin/buddycom/periods"}, {"PUT", "/api/admin/buddycom/periods/1"},
	}
	for _, r := range routes {
		if code, _ := anyDo(f.anon, r.method, r.path, map[string]any{}); code != http.StatusUnauthorized {
			t.Errorf("anon %s %s = %d, want 401", r.method, r.path, code)
		}
		if code, _ := anyDo(f.yamada, r.method, r.path, map[string]any{"csv": bcCSV, "password": "x"}); code != http.StatusForbidden {
			t.Errorf("member %s %s = %d, want 403", r.method, r.path, code)
		}
	}
	for _, path := range []string{"/api/app/buddycom", "/api/app/buddycom/viewed"} {
		method := "GET"
		if strings.HasSuffix(path, "viewed") {
			method = "POST"
		}
		if code, _ := anyDo(f.anon, method, path, nil); code != http.StatusUnauthorized {
			t.Errorf("anon %s = %d, want 401", path, code)
		}
	}
	// 配布期間が未設定なので、本人のカードは 404（旧 Hono と同じ）
	if code, v := anyDo(f.yamada, "GET", "/api/app/buddycom", nil); code != http.StatusNotFound || errCode(v) != "not_found" {
		t.Errorf("yamada card without period = %d %v", code, v)
	}
}

// TestBuddycomImportAndPreviewInGo は取込の突き合わせ（プレビュー・保存・422）と、教員・共用の行の保存（16-FR-10）を確かめる。
func TestBuddycomImportAndPreviewInGo(t *testing.T) {
	f := bcSetup(t)
	code, v := anyDo(f.admin, "POST", "/api/admin/buddycom/preview", map[string]any{"csv": bcCSV})
	if code != http.StatusOK {
		t.Fatalf("preview = %d %v", code, v)
	}
	m := asMap(t, v)
	if m["accounts"] != 4.0 || m["matched"] != 2.0 || m["excluded"] != 1.0 || m["ignored"] != 0.0 {
		t.Errorf("preview counts = %v", m)
	}
	if un := m["unmatched"].([]any); len(un) != 2 {
		t.Errorf("unmatched = %v", un)
	}
	if em := m["emailMismatches"].([]any); len(em) != 1 || asMap(t, em[0])["csvEmail"] != "I99999@nara.kosen-ac.jp" {
		t.Errorf("emailMismatches = %v", em)
	}
	if wa := m["withoutAccount"].([]any); len(wa) != 2 {
		t.Errorf("withoutAccount = %v", wa)
	}
	if n := countRows(t, f, `SELECT count(*) FROM buddycom_accounts`); n != 0 {
		t.Errorf("preview saved %d rows", n)
	}

	code, v = anyDo(f.admin, "POST", "/api/admin/buddycom/import", map[string]any{"csv": bcCSV})
	if code != http.StatusOK || asMap(t, v)["imported"] != 4.0 || asMap(t, v)["matched"] != 2.0 {
		t.Fatalf("import = %d %v", code, v)
	}
	// 教員・共用アカウントの行も保存する（学籍番号の列に、CSV の ID のまま）
	if n := countRows(t, f, `SELECT count(*) FROM buddycom_accounts WHERE student_no IN ('10001','10002','10003','teacher1')`); n != 4 {
		t.Errorf("stored rows = %d, want 4 (teacher rows kept)", n)
	}
	// パスワードは暗号文で、平文は入らない
	var enc []byte
	f.pool.QueryRow(context.Background(), `SELECT password_enc FROM buddycom_accounts WHERE student_no = '10001'`).Scan(&enc)
	if strings.Contains(string(enc), "secret-yamada") || len(enc) == 0 {
		t.Errorf("password must be encrypted")
	}
	if n := countRows(t, f, `SELECT count(*) FROM audit_event WHERE action = 'buddycom.import' AND changes::text NOT LIKE '%secret-%'`); n != 1 {
		t.Errorf("import audit rows = %d", n)
	}

	// 不正な行（パスワードが空）は 422 で、何も保存しない
	bad := "#コマンド,ユーザーID,ユーザー表示名,パスワード\nUPDATE,10009,A,\n"
	code, v = anyDo(f.admin, "POST", "/api/admin/buddycom/import", map[string]any{"csv": bad})
	if code != http.StatusUnprocessableEntity || len(asMap(t, v)["errors"].([]any)) != 1 {
		t.Errorf("bad import = %d %v", code, v)
	}
}

// TestBuddycomAdminAccountInGo は個別の登録・表示（ログインIDの手動指定・学籍番号のない人・履歴）を確かめる。
func TestBuddycomAdminAccountInGo(t *testing.T) {
	f := bcSetup(t)
	put := func(id string, body map[string]any) (int, any) {
		return anyDo(f.admin, "PUT", "/api/admin/buddycom/users/"+id, body)
	}
	code, v := put("8002", map[string]any{"password": "solo-pass"})
	if code != http.StatusOK || asMap(t, v)["loginId"] != "10001@nara-k.ac.jp" {
		t.Fatalf("put = %d %v", code, v)
	}
	if n := countRows(t, f, `SELECT count(*) FROM audit_event WHERE action = 'buddycom.account' AND changes::text NOT LIKE '%solo-pass%'`); n != 1 {
		t.Errorf("account audit rows = %d", n)
	}
	// 表示は管理者だけ。履歴には残る（パスワードは残らない）
	code, v = anyDo(f.admin, "GET", "/api/admin/buddycom/users/8002", nil)
	if code != http.StatusOK || asMap(t, v)["password"] != "solo-pass" {
		t.Errorf("reveal = %d %v", code, v)
	}
	if n := countRows(t, f, `SELECT count(*) FROM audit_event WHERE action = 'buddycom.view' AND resource_id = '8002'`); n != 1 {
		t.Errorf("view audit rows = %d", n)
	}
	// ログインIDを手動で決め、省くと今のまま、空で元に戻る
	if _, v := put("8002", map[string]any{"password": "p2", "loginId": "custom@example.test"}); asMap(t, v)["loginId"] != "custom@example.test" {
		t.Errorf("manual login id = %v", v)
	}
	put("8002", map[string]any{"password": "p3"})
	if _, v := anyDo(f.admin, "GET", "/api/admin/buddycom/users/8002", nil); asMap(t, v)["loginId"] != "custom@example.test" {
		t.Errorf("login id kept = %v", v)
	}
	put("8002", map[string]any{"password": "p4", "loginId": ""})
	if _, v := anyDo(f.admin, "GET", "/api/admin/buddycom/users/8002", nil); asMap(t, v)["loginId"] != "10001@nara-k.ac.jp" {
		t.Errorf("login id reset = %v", v)
	}
	// 学籍番号のない人は、ログインIDがないと登録できない
	if code, v := put("8004", map[string]any{"password": "x"}); code != http.StatusBadRequest || errCode(v) != "login_id_required" {
		t.Errorf("no student no = %d %v", code, v)
	}
	if code, _ := put("8004", map[string]any{"password": "teacher-pass", "loginId": "teacher@example.test"}); code != http.StatusOK {
		t.Errorf("teacher put = %d", code)
	}
	if code, _ := put("999", map[string]any{"password": "x"}); code != http.StatusNotFound {
		t.Errorf("unknown user = %d", code)
	}
	if code, _ := put("8002", map[string]any{"password": " "}); code != http.StatusBadRequest {
		t.Errorf("blank password = %d", code)
	}
	if code, _ := anyDo(f.admin, "GET", "/api/admin/buddycom/users/abc", nil); code != http.StatusNotFound {
		t.Errorf("non-numeric id = %d", code)
	}
}

// TestBuddycomCardInGo は本人のカード（期間・初回表示・no-store・他人の分が取れないこと）を確かめる。
func TestBuddycomCardInGo(t *testing.T) {
	f := bcSetup(t)
	anyDo(f.admin, "POST", "/api/admin/buddycom/import", map[string]any{"csv": bcCSV})
	card := func(c *client) (int, any) { return anyDo(c, "GET", "/api/app/buddycom", nil) }

	if code, _ := card(f.yamada); code != http.StatusNotFound {
		t.Errorf("no period = %d", code)
	}
	f.setPeriod(t, bcNow.Add(time.Hour), bcNow.Add(5*time.Hour))
	if code, _ := card(f.yamada); code != http.StatusNotFound {
		t.Errorf("before period = %d", code)
	}
	f.setPeriod(t, bcNow.Add(-5*time.Hour), bcNow.Add(-time.Hour))
	if code, _ := card(f.yamada); code != http.StatusNotFound {
		t.Errorf("after period = %d", code)
	}
	if code, _ := anyDo(f.yamada, "POST", "/api/app/buddycom/viewed", nil); code != http.StatusNotFound {
		t.Errorf("viewed outside = %d", code)
	}
	f.setPeriod(t, bcOpen["opens"], bcOpen["closes"])

	resp, body := f.yamada.do("GET", "/api/app/buddycom", nil)
	if resp.StatusCode != http.StatusOK || body["loginId"] != "10001@nara-k.ac.jp" || body["password"] != "secret-yamada" {
		t.Fatalf("own card = %d %v", resp.StatusCode, body)
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("cache-control = %q", resp.Header.Get("Cache-Control"))
	}
	// 他人の分は、ユーザーを指定しても取れない（クエリは無視される）
	_, body = f.yamada.do("GET", "/api/app/buddycom?userId=8003&studentNo=10002", nil)
	if body["loginId"] != "10001@nara-k.ac.jp" {
		t.Errorf("query must not select another user: %v", body)
	}
	if _, v := card(f.suzuki); asMap(t, v)["password"] != "secret-suzuki" {
		t.Errorf("suzuki card = %v", v)
	}
	// 管理者は期間外でも自分の分を見られる（アカウントがなければ 404）。学籍番号のない人は 404
	if code, _ := card(f.teacher); code != http.StatusNotFound {
		t.Errorf("no account = %d", code)
	}
	// 初めての表示だけ記録する
	anyDo(f.yamada, "POST", "/api/app/buddycom/viewed", nil)
	var first time.Time
	f.pool.QueryRow(context.Background(), `SELECT first_viewed_at FROM buddycom_accounts WHERE student_no = '10001'`).Scan(&first)
	anyDo(f.yamada, "POST", "/api/app/buddycom/viewed", nil)
	var second time.Time
	f.pool.QueryRow(context.Background(), `SELECT first_viewed_at FROM buddycom_accounts WHERE student_no = '10001'`).Scan(&second)
	if first.IsZero() || !first.Equal(second) {
		t.Errorf("first viewed must be kept: %v %v", first, second)
	}
}

// TestBuddycomStatusAndPeriodsInGo は配布状況（パスワードを含まない）と、配布期間の設定と部門の状況を確かめる。
func TestBuddycomStatusAndPeriodsInGo(t *testing.T) {
	f := bcSetup(t)
	anyDo(f.admin, "POST", "/api/admin/buddycom/import", map[string]any{"csv": bcCSV})
	code, v := anyDo(f.admin, "GET", "/api/admin/buddycom/status", nil)
	if code != http.StatusOK || strings.Contains(stringify(v), "secret-") {
		t.Fatalf("status = %d %v", code, v)
	}
	sum := asMap(t, asMap(t, v)["summary"])
	if sum["accounts"] != 4.0 || sum["matched"] != 2.0 || sum["viewed"] != 0.0 || sum["unviewed"] != 2.0 {
		t.Errorf("summary = %v", sum)
	}

	put := func(path string, body map[string]any) int {
		c, _ := anyDo(f.admin, "PUT", "/api/admin/buddycom/periods"+path, body)
		return c
	}
	open := map[string]any{"opensAt": bcOpen["opens"].Format(time.RFC3339), "closesAt": bcOpen["closes"].Format(time.RFC3339)}
	if put("", open) != http.StatusOK {
		t.Fatal("global period")
	}
	if put("/1", map[string]any{"opensAt": bcNow.Add(5 * time.Hour).Format(time.RFC3339), "closesAt": bcNow.Add(9 * time.Hour).Format(time.RFC3339)}) != http.StatusOK {
		t.Fatal("dept period")
	}
	if put("/2", map[string]any{"opensAt": bcNow.Format(time.RFC3339), "closesAt": nil}) != http.StatusBadRequest {
		t.Error("half period must be 400")
	}
	if put("/1", map[string]any{"opensAt": bcNow.Add(9 * time.Hour).Format(time.RFC3339), "closesAt": bcNow.Add(5 * time.Hour).Format(time.RFC3339)}) != http.StatusBadRequest {
		t.Error("closes before opens must be 400")
	}
	if put("/99", open) != http.StatusNotFound {
		t.Error("unknown department must be 404")
	}
	_, v = anyDo(f.admin, "GET", "/api/admin/buddycom/periods", nil)
	global := asMap(t, asMap(t, v)["global"])
	if global["state"] != "open" {
		t.Errorf("global state = %v", global)
	}
	d1 := asMap(t, asMap(t, v)["departments"].([]any)[0])
	if d1["departmentId"] != 1.0 || d1["target"] != 1.0 || d1["viewed"] != 0.0 {
		t.Errorf("dept 1 = %v", d1)
	}
	if eff := asMap(t, d1["effective"]); eff["state"] != "before" || eff["from"] != "department" {
		t.Errorf("dept 1 effective = %v", eff)
	}
	// 両方空で全体に戻す（行を消す）
	put("/1", map[string]any{"opensAt": nil, "closesAt": nil})
	if n := countRows(t, f, `SELECT count(*) FROM buddycom_periods`); n != 0 {
		t.Errorf("department period rows = %d, want 0", n)
	}
}

// TestBuddycomCardHasPassword は、取り込んだパスワードだけで配る（SAML は使わない。案内はない）ことと、
// 廃止した口（グループ・階層・一括 CSV）が 404 のままなことを確かめる。
func TestBuddycomCardHasPassword(t *testing.T) {
	f := bcSetup(t)
	csv := "#コマンド,ユーザーID,ユーザー表示名,パスワード\nUPDATE,10001,山田 太郎,pw-1\n"
	if code, v := anyDo(f.admin, "POST", "/api/admin/buddycom/import", map[string]any{"csv": csv}); code != http.StatusOK || asMap(t, v)["imported"] != 1.0 {
		t.Fatalf("import = %d %v", code, v)
	}
	f.setPeriod(t, bcOpen["opens"], bcOpen["closes"])
	_, card := anyDo(f.yamada, "GET", "/api/app/buddycom", nil)
	if asMap(t, card)["password"] != "pw-1" {
		t.Errorf("card = %v", card)
	}
	if _, has := asMap(t, card)["guidance"]; has {
		t.Errorf("card must not have guidance: %v", card)
	}
	for _, r := range []struct{ method, path string }{
		{"GET", "/api/admin/buddycom/groups"}, {"GET", "/api/admin/buddycom/hierarchy"}, {"POST", "/api/admin/buddycom/export"},
	} {
		if code, _ := anyDo(f.admin, r.method, r.path, nil); code != http.StatusNotFound {
			t.Errorf("%s %s = %d, want 404", r.method, r.path, code)
		}
	}
}

// TestBuddycomLegacyCiphertextInGo は、旧 Hono の暗号文（server/src の crypto.ts で作ったもの）を Go が読むこと（16-FR-11）と、
// 再暗号化（hr buddycom reencrypt）が旧い行だけを書き直し、何度動かしても安全なことを確かめる。
func TestBuddycomLegacyCiphertextInGo(t *testing.T) {
	f := bcSetup(t)
	// 旧 Hono の暗号文（鍵 0〜31、学籍番号 10001、平文「Pass-0001 パス」）
	legacy, _ := base64.StdEncoding.DecodeString("3H6BT0q0XZ9EY2o5Tgk35Pp4hPZgHJPTnc2rMI5cIwCTXzd14rj2NkGHOHM=")
	f.exec(`INSERT INTO buddycom_accounts (student_no, display_name, password_enc, imported_at, registered_at) VALUES ('10001', '山田', $1, now(), now())`, legacy)
	f.setPeriod(t, bcOpen["opens"], bcOpen["closes"])
	_, card := anyDo(f.yamada, "GET", "/api/app/buddycom", nil)
	if asMap(t, card)["password"] != "Pass-0001 パス" {
		t.Fatalf("legacy card = %v", card)
	}

	kr, err := crypto.ParseKeyring(map[string]string{"buddycom": "k1:" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32))})
	if err != nil {
		t.Fatal(err)
	}
	res, err := app.RunBuddycomReencrypt(context.Background(), f.pool, kr, buddycomLegacyKey, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil || res.Rewritten != 1 || res.Failed != 0 {
		t.Fatalf("reencrypt = %+v, %v", res, err)
	}
	var enc []byte
	f.pool.QueryRow(context.Background(), `SELECT password_enc FROM buddycom_accounts WHERE student_no = '10001'`).Scan(&enc)
	if len(enc) == 0 || enc[0] != 1 || string(enc) == string(legacy) {
		t.Errorf("row must be rewritten to the envelope format")
	}
	_, card = anyDo(f.yamada, "GET", "/api/app/buddycom", nil)
	if asMap(t, card)["password"] != "Pass-0001 パス" {
		t.Errorf("card after reencrypt = %v", card)
	}
	// 2回目は何も書き直さない。1回の実行は操作履歴に1件
	res2, err := app.RunBuddycomReencrypt(context.Background(), f.pool, kr, buddycomLegacyKey, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil || res2.Rewritten != 0 {
		t.Errorf("second run = %+v, %v", res2, err)
	}
	if n := countRows(t, f, `SELECT count(*) FROM audit_event WHERE action = 'buddycom.reencrypt'`); n != 2 {
		t.Errorf("reencrypt audit rows = %d, want 2 (one per run)", n)
	}
}

// --- 小さな補助 ---

func countRows(t *testing.T, f *bcFixture, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func auditActionsOf(t *testing.T, f *bcFixture, like string) []string {
	t.Helper()
	rows, err := f.pool.Query(context.Background(), `SELECT action FROM audit_event WHERE action LIKE $1 ORDER BY seq`, like)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a string
		_ = rows.Scan(&a)
		out = append(out, a)
	}
	return out
}

func stringify(v any) string {
	b := &strings.Builder{}
	var walk func(any)
	walk = func(x any) {
		switch y := x.(type) {
		case string:
			b.WriteString(y)
		case map[string]any:
			for k, w := range y {
				b.WriteString(k)
				walk(w)
			}
		case []any:
			for _, w := range y {
				walk(w)
			}
		}
	}
	walk(v)
	return b.String()
}
