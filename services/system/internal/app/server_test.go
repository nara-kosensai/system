package app_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"testing"
	"time"

	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/services/system/internal/app"
)

func setup(t *testing.T) (*app.Server, *httptest.Server) {
	t.Helper()
	return setupWith(t, nil)
}

func setupWith(t *testing.T, edit func(*config.Config)) (*app.Server, *httptest.Server) {
	t.Helper()
	pool := testdb.New(t, true)
	cfg := &config.Config{
		Env: "test", Addr: "127.0.0.1:0", DatabaseURL: pool.Config().ConnString(),
		AuthURL: "https://hr.example", EncKeys: map[string]string{}, ShutdownTimeout: 5 * time.Second, BodyLimitBytes: 1 << 20,
		Compress: true,
	}
	if edit != nil {
		edit(cfg)
	}
	srv, cleanup, err := app.InitializeServer(context.Background(), cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	return srv, ts
}

func TestRoutingAndHeaders(t *testing.T) {
	_, ts := setup(t)

	get := func(p string) *http.Response {
		res, err := http.Get(ts.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := get("/api/v1/meta")
	var meta struct{ Version string }
	_ = json.NewDecoder(res.Body).Decode(&meta)
	if res.StatusCode != 200 || meta.Version != "test" {
		t.Fatalf("meta: %d %+v", res.StatusCode, meta)
	}
	if res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("X-Request-Id") == "" {
		t.Error("API の応答に no-store・X-Request-Id がない")
	}
	if res := get("/api/v1/nope"); res.StatusCode != 404 || res.Header.Get("Content-Type") != "application/problem+json" {
		t.Errorf("未知の /api/v1: %d", res.StatusCode)
	}
	if res := get("/readyz"); res.StatusCode != 200 {
		b, _ := io.ReadAll(res.Body)
		t.Errorf("readyz: %d %s", res.StatusCode, b)
	}
	// どの受け口にもない旧 URL は、旧 API と同じ 404 の形
	res = get("/api/auth/csrf")
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 404 || string(b) != `{"error":"not_found"}` {
		t.Fatalf("受け口のない /api: %d %s", res.StatusCode, b)
	}
	for _, k := range []string{"Content-Security-Policy", "Permissions-Policy", "X-Frame-Options"} {
		if n := len(res.Header.Values(k)); n != 1 {
			t.Errorf("応答の %s が %d 個", k, n)
		}
	}
	// STATIC_DIR がなければ SPA は配らない
	if res := get("/admin/users"); res.StatusCode != 404 {
		t.Errorf("SPA なしの画面の URL: %d", res.StatusCode)
	}
}

func TestCrossSitePostRejected(t *testing.T) {
	_, ts := setup(t)
	req, _ := http.NewRequest("POST", ts.URL+"/api/v1/meta", strings.NewReader("{}"))
	req.Header.Set("Sec-Fetch-Site", "same-origin") // ブラウザの要求と同じ（19-FR-20）
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 403 {
		t.Fatalf("別サイトからの POST が %d", res.StatusCode)
	}
}

// SIGTERM の後、処理中の要求は終わり、新しい要求は受け付けない（01-FR-16）。
func TestGracefulShutdown(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	srv, _ := setup(t)
	next := srv.Handler
	srv.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/slow" {
			next.ServeHTTP(w, r)
			return
		}
		close(started)
		<-release
		_, _ = w.Write([]byte("done"))
	})
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	srv.Cfg.Addr = ln.Addr().String()
	ln.Close()
	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan error)
	go func() { runDone <- srv.Run(ctx) }()
	base := "http://" + srv.Cfg.Addr
	for range 50 {
		if res, err := http.Get(base + "/healthz"); err == nil {
			res.Body.Close()
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	got := make(chan string)
	go func() {
		res, err := http.Get(base + "/slow")
		if err != nil {
			got <- err.Error()
			return
		}
		b, _ := io.ReadAll(res.Body)
		got <- string(b)
	}()
	<-started
	cancel()
	time.Sleep(100 * time.Millisecond)
	if !srv.Drain.Draining() {
		t.Fatal("停止中になっていない")
	}
	if _, err := http.Get(base + "/healthz"); err == nil {
		t.Error("停止の開始後に新しい接続を受け付けた")
	}
	close(release)
	if s := <-got; s != "done" {
		t.Fatalf("処理中の要求が終わらなかった: %s", s)
	}
	if err := <-runDone; err != nil {
		t.Fatal(err)
	}
}

func TestOpRulesNoCompress(t *testing.T) {
	rules, err := app.ProvideOpRules()
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"DevLogin"} {
		if !rules[op].NoCompress {
			t.Errorf("%s に x-no-compress がない（セッションの作成は圧縮しない）", op)
		}
	}
	if rules["GetMeta"].NoCompress {
		t.Error("getMeta は圧縮してよい")
	}
}

// STATIC_DIR があれば SPA を配る。/api/ は SPA にしない。
func TestStaticServed(t *testing.T) {
	dir := t.TempDir()
	index := "<!doctype html><title>hr</title>" + strings.Repeat("<!-- x -->", 200)
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
	_, ts := setupWith(t, func(c *config.Config) { c.StaticDir = dir })
	get := func(p string) (*http.Response, string) {
		req, _ := http.NewRequest("GET", ts.URL+p, nil)
		req.Header.Set("Accept-Encoding", "zstd")
		res, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		return res, string(b)
	}
	res, _ := get("/admin/users")
	if res.StatusCode != 200 || res.Header.Get("Content-Encoding") != "zstd" || !strings.Contains(res.Header.Get("Content-Security-Policy"), "frame-ancestors") {
		t.Fatalf("SPA: %d enc=%q", res.StatusCode, res.Header.Get("Content-Encoding"))
	}
	if vary := res.Header.Values("Vary"); len(vary) != 1 {
		t.Errorf("Vary が重複: %v", vary)
	}
	if res, body := get("/api/nope"); res.StatusCode != 404 || strings.Contains(body, "doctype") {
		t.Errorf("/api/ の知らない URL: %d %q", res.StatusCode, body)
	}
}

// 違反報告の受け口（19-FR-12）: 別サイトの判定から外れ、64KB・種類・IP ごとの上限を守り、同じ違反は件数だけ増やす。
func TestReportsReceiver(t *testing.T) {
	srv, ts := setup(t)
	post := func(ct, body string, hdr ...string) *http.Response {
		req, _ := http.NewRequest("POST", ts.URL+"/api/v1/reports", strings.NewReader(body))
		req.Header.Set("Content-Type", ct)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res
	}
	rep := `[{"type":"csp-violation","body":{"documentURL":"https://hr.example/admin?x=1","effectiveDirective":"script-src-elem","blockedURL":"inline","sourceFile":"https://hr.example/","lineNumber":1,"disposition":"report","sample":"secret"}}]`
	// ブラウザは別サイトの文脈（拡張機能の注入など）からも送るので、Sec-Fetch-Site で拒否しない
	if res := post("application/reports+json", rep, "Sec-Fetch-Site", "cross-site", "Origin", "https://elsewhere.example"); res.StatusCode != 204 {
		t.Fatalf("reports+json: %d", res.StatusCode)
	}
	if res := post("application/reports+json", rep); res.StatusCode != 204 {
		t.Fatalf("reports+json 2回目: %d", res.StatusCode)
	}
	legacy := `{"csp-report":{"document-uri":"https://hr.example/","violated-directive":"img-src 'self'","blocked-uri":"https://img.example/a.png?u=1"}}`
	if res := post("application/csp-report", legacy); res.StatusCode != 204 {
		t.Fatalf("csp-report: %d", res.StatusCode)
	}
	if res := post("application/json", rep); res.StatusCode != http.StatusUnsupportedMediaType {
		t.Errorf("application/json: %d", res.StatusCode)
	}
	if res := post("application/csp-report", strings.Repeat("x", 65<<10)); res.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("64KB 超: %d", res.StatusCode)
	}

	var n int
	var count int64
	var doc, sample string
	if err := srv.Pool.QueryRow(context.Background(), `SELECT count(*) FROM csp_reports`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("集計の行数 %d %v", n, err)
	}
	_ = srv.Pool.QueryRow(context.Background(), `SELECT count, document_url, blocked_url FROM csp_reports WHERE directive = 'script-src-elem'`).Scan(&count, &doc, &sample)
	if count != 2 || doc != "https://hr.example/admin" {
		t.Errorf("同じ違反は件数だけ増やす: count=%d doc=%s", count, doc)
	}
	var blocked string
	_ = srv.Pool.QueryRow(context.Background(), `SELECT blocked_url FROM csp_reports WHERE directive = 'img-src'`).Scan(&blocked)
	if blocked != "https://img.example/a.png" {
		t.Errorf("クエリを除いていない: %s", blocked)
	}

	// IP ごとに 60件/分。上限を超えたら 429 になる。
	// 枠は分の境目で切り替わるので、回数を固定して数えると、境目をまたいだときに落ちる。
	// 2 つの枠にまたがっても、どちらかの枠には 61 件以上届くので、130 件までに必ず 429 になる。
	var last *http.Response
	for i := 0; i < 130; i++ {
		last = post("application/reports+json", `[]`)
		if last.StatusCode == http.StatusTooManyRequests {
			break
		}
	}
	if last.StatusCode != http.StatusTooManyRequests || last.Header.Get("Retry-After") == "" {
		t.Errorf("上限を超えても %d", last.StatusCode)
	}
}

func TestReportingHeaders(t *testing.T) {
	_, ts := setup(t)
	res, err := http.Get(ts.URL + "/api/v1/meta")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.Header.Get("Reporting-Endpoints") != `csp="/api/v1/reports"` {
		t.Errorf("Reporting-Endpoints = %q", res.Header.Get("Reporting-Endpoints"))
	}
	for _, h := range []string{"Content-Security-Policy", "Content-Security-Policy-Report-Only"} {
		if !strings.Contains(res.Header.Get(h), "report-to csp") || !strings.Contains(res.Header.Get(h), "report-uri /api/v1/reports") {
			t.Errorf("%s に送り先がない: %s", h, res.Header.Get(h))
		}
	}
}

// 時間割の遅延は、旧 URL でも本人確認をする（未ログインは 401）。
func TestProgressRequiresLogin(t *testing.T) {
	_, ts := setup(t)
	for _, c := range [][2]string{{"GET", "/api/admin/progress"}, {"PUT", "/api/admin/progress/2026-11-07_1215_38"}} {
		req, _ := http.NewRequest(c[0], ts.URL+c[1], strings.NewReader(`{"delayMinutes":1}`))
		req.Header.Set("Sec-Fetch-Site", "same-origin") // ブラウザの要求と同じ（19-FR-20）
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized || res.Header.Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s %s: %d %s（401 のはず）", c[0], c[1], res.StatusCode, res.Header.Get("Content-Type"))
		}
	}
}

// 2つ目の要素の入力は、待ち状態（pre-session）がなければ通らない（05-FR-10）。
func TestSecondFactorRequiresPendingLogin(t *testing.T) {
	_, ts := setup(t)
	for _, p := range []string{"/api/v1/auth/second-factor/totp", "/api/v1/auth/second-factor/recovery-code"} {
		req, _ := http.NewRequest("POST", ts.URL+p, strings.NewReader(`{"code":"123456"}`))
		req.Header.Set("Sec-Fetch-Site", "same-origin") // ブラウザの要求と同じ（19-FR-20）
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode == http.StatusOK || res.StatusCode == http.StatusNoContent {
			t.Errorf("%s: 待ち状態がないのに %d", p, res.StatusCode)
		}
	}
}

// 招待のリンクの管理は、ログインしていなければ 401 で止める。
func TestInviteLinksRequireLogin(t *testing.T) {
	_, ts := setup(t)
	for _, c := range [][2]string{{"GET", "/api/v1/invite-links"}, {"POST", "/api/v1/invite-links"}} {
		req, _ := http.NewRequest(c[0], ts.URL+c[1], strings.NewReader(`{"affiliation":"student"}`))
		req.Header.Set("Sec-Fetch-Site", "same-origin") // ブラウザの要求と同じ（19-FR-20）
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s: %d", c[0], c[1], res.StatusCode)
		}
	}
}

// 台帳の API は管理者だけ。未ログインは 401 で止める。
func TestDirectoryAdminRequiresLogin(t *testing.T) {
	_, ts := setup(t)
	for _, c := range [][3]string{
		{"POST", "/api/v1/organizations", `{"name":"x","kind":"club"}`},
		{"POST", "/api/v1/participations", `{}`},
		{"GET", "/api/v1/participations/" + uuid.NewString(), ""},
	} {
		req, _ := http.NewRequest(c[0], ts.URL+c[1], strings.NewReader(c[2]))
		req.Header.Set("Sec-Fetch-Site", "same-origin") // ブラウザの要求と同じ（19-FR-20）
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s: %d", c[0], c[1], res.StatusCode)
		}
	}
}
