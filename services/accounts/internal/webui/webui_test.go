package webui

import (
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/fumikun/hr/libs/go/platform/httpx"
)

// testHandler は本番と同じ（セキュリティヘッダーを付けて）画面の経路を組む。
func testHandler(t *testing.T) http.Handler {
	t.Helper()
	mux := http.NewServeMux()
	Register(mux)
	return httpx.SecurityHeaders()(mux)
}

func get(t *testing.T, h http.Handler, path string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// 画面の経路（実際の URL の形で）
var pagePaths = []string{
	"/login",
	"/login/second-factor",
	"/consent",
	"/logged-out",
	"/saml/continue",
	"/settings",
	"/settings/security",
	"/admin/apps",
	"/admin/saml",
	"/admin/approvals",
}

func TestPagesReturnHTMLWithSecurityHeadersAndNoStore(t *testing.T) {
	h := testHandler(t)
	for _, p := range pagePaths {
		rec := get(t, h, p, nil)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status %d", p, rec.Code)
			continue
		}
		hd := rec.Header()
		if ct := hd.Get("Content-Type"); ct != "text/html; charset=utf-8" {
			t.Errorf("%s: Content-Type %q", p, ct)
		}
		if cc := hd.Get("Cache-Control"); cc != "no-store" {
			t.Errorf("%s: Cache-Control %q（人ごとの画面はキャッシュさせない）", p, cc)
		}
		for _, name := range []string{"Content-Security-Policy", "X-Frame-Options", "X-Content-Type-Options", "Referrer-Policy", "Strict-Transport-Security", "X-Robots-Tag"} {
			if hd.Get(name) == "" {
				t.Errorf("%s: %s がない", p, name)
			}
		}
		csp := hd.Get("Content-Security-Policy")
		if p == "/saml/continue" {
			if !strings.Contains(csp, "form-action 'self' https:") {
				t.Errorf("/saml/continue の CSP が SP への送信を許していない: %q", csp)
			}
		} else if !strings.Contains(csp, "default-src 'self'") || strings.Contains(csp, "unsafe-eval") {
			t.Errorf("%s: CSP %q", p, csp)
		}
		body := rec.Body.String()
		if !strings.Contains(body, `<html lang="ja">`) || !strings.Contains(body, "<title>") {
			t.Errorf("%s: 日本語の HTML になっていない", p)
		}
	}
}

func TestPagesHaveNoInlineScriptOrStyle(t *testing.T) {
	inlineScript := regexp.MustCompile(`<script(\s[^>]*)?>`)
	inlineHandler := regexp.MustCompile(`(?i)\son[a-z]+\s*=`)
	styleAttr := regexp.MustCompile(`(?i)\sstyle\s*=`)
	entries, err := fs.ReadDir(files, "pages")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		b, err := fs.ReadFile(files, "pages/"+e.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range inlineScript.FindAllString(string(b), -1) {
			if !strings.Contains(m, "src=") {
				t.Errorf("%s: インラインの script は使わない: %s", e.Name(), m)
			}
		}
		if inlineHandler.Match(b) {
			t.Errorf("%s: イベント属性（onclick など）は使わない", e.Name())
		}
		if styleAttr.Match(b) {
			t.Errorf("%s: style 属性は使わない", e.Name())
		}
	}
}

func TestPagesAreNotFoundForUnknownPaths(t *testing.T) {
	h := testHandler(t)
	for _, p := range []string{"/nope", "/login/other", "/invite", "/invite/abc", "/ui/"} {
		if rec := get(t, h, p, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s: status %d（404 のはず）", p, rec.Code)
		}
	}
}

func TestAssetsContentTypesAndValidators(t *testing.T) {
	h := testHandler(t)
	cases := map[string]string{
		"/ui/lib.js":   "text/javascript; charset=utf-8",
		"/ui/login.js": "text/javascript; charset=utf-8",
		"/ui/app.css":  "text/css; charset=utf-8",

		"/ui/favicon.svg":          "image/svg+xml",
		"/ui/favicon-48.png":       "image/png",
		"/ui/apple-touch-icon.png": "image/png",
	}
	for p, ct := range cases {
		rec := get(t, h, p, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d", p, rec.Code)
		}
		if got := rec.Header().Get("Content-Type"); got != ct {
			t.Errorf("%s: Content-Type %q, want %q", p, got, ct)
		}
		etag := rec.Header().Get("ETag")
		if etag == "" {
			t.Errorf("%s: ETag がない", p)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("%s: Cache-Control %q（再検証させる）", p, cc)
		}
		again := get(t, h, p, map[string]string{"If-None-Match": etag})
		if again.Code != http.StatusNotModified {
			t.Errorf("%s: 同じ ETag で %d（304 のはず）", p, again.Code)
		}
	}
	// HTML と、知らない拡張子は /ui/ から配らない
	for _, p := range []string{"/ui/login.html", "/ui/missing.js", "/ui/lib.js.map", "/ui/%2e%2e%2fmain.go"} {
		if rec := get(t, h, p, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s: status %d（404 のはず）", p, rec.Code)
		}
	}
	// 中身の版（ETag）は、内容で決まる。内容が違えば違う
	a := get(t, h, "/ui/lib.js", nil).Header().Get("ETag")
	b := get(t, h, "/ui/login.js", nil).Header().Get("ETag")
	if a == b {
		t.Errorf("別の資産の ETag が同じ")
	}
}

// 画面が参照する資産（script の src・stylesheet）は、すべて埋め込まれている
func TestPagesReferenceEmbeddedAssets(t *testing.T) {
	ref := regexp.MustCompile(`(?:src|href)="/ui/([^"]+)"`)
	entries, err := fs.ReadDir(files, "pages")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		b, _ := fs.ReadFile(files, "pages/"+e.Name())
		for _, m := range ref.FindAllStringSubmatch(string(b), -1) {
			if _, err := fs.Stat(files, "assets/"+m[1]); err != nil {
				t.Errorf("%s: %s が埋め込まれていない", e.Name(), m[1])
			}
		}
	}
}

// すべての画面がアイコンを版つきの URL で指し、/favicon.ico も同じアイコンへ送る
func TestPagesHaveFavicon(t *testing.T) {
	h := testHandler(t)
	for _, p := range pagePaths {
		body := get(t, h, p, nil).Body.String()
		for _, name := range []string{"favicon.svg", "favicon-48.png", "apple-touch-icon.png"} {
			if !strings.Contains(body, `href="/ui/`+name+`?v=`) {
				t.Errorf("%s: %s を指していない", p, name)
			}
		}
	}
	rec := get(t, h, "/favicon.ico", nil)
	if loc := rec.Header().Get("Location"); rec.Code != http.StatusFound || loc != "/ui/favicon-48.png" {
		t.Errorf("/favicon.ico: status %d, Location %q", rec.Code, loc)
	}
}

var (
	jsImport = regexp.MustCompile(`from'\./([^']+)'|from '\./([^']+)'`)
)

// 画面の HTML が React のマウント先（#root）を持ち、スクリプトの import がすべて埋め込まれた資産を指すことを確かめる。
func TestScriptsMatchTheirPages(t *testing.T) {
	pairs := map[string]string{
		"login.js":         "login.html",
		"second-factor.js": "second-factor.html",
		"consent.js":       "consent.html",
		"logged-out.js":    "logged-out.html",
		"saml.js":          "saml-continue.html",
		"settings.js":      "settings.html",
	}
	keys := make([]string, 0, len(pairs))
	for k := range pairs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, js := range keys {
		src, err := fs.ReadFile(files, "assets/"+js)
		if err != nil {
			t.Fatal(err)
		}
		html, err := fs.ReadFile(files, "pages/"+pairs[js])
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(html), `id="root"`) {
			t.Errorf("%s: id=\"root\" がない", pairs[js])
		}
		for _, m := range jsImport.FindAllStringSubmatch(string(src), -1) {
			name := m[1]
			if name == "" {
				name = m[2]
			}
			if _, err := fs.Stat(files, "assets/"+name); err != nil {
				t.Errorf("%s: import %q が埋め込まれていない", js, name)
			}
		}
	}
}

func TestEmbeddedFilesExist(t *testing.T) {
	// 画面の経路は、すべて HTML のファイルを持つ（panic しないこと）
	for route, file := range pageFiles {
		if _, err := fs.Stat(files, "pages/"+file); err != nil {
			t.Errorf("%s: %s がない", route, file)
		}
	}
	// 資産の本文を読めること
	b, err := io.ReadAll(mustOpen(t, "assets/lib.js"))
	if err != nil || len(b) == 0 {
		t.Fatalf("lib.js を読めない: %v", err)
	}
}

func mustOpen(t *testing.T, name string) fs.File {
	t.Helper()
	f, err := files.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

// TestAssetURLsCarryVersions は、HTML と JavaScript の資産の参照に内容の版（?v=）が付き、
// 版の付いた URL は長く持たせ、版の無い URL は毎回確かめさせることを確かめる。
func TestAssetURLsCarryVersions(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux)
	get := func(u string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, u, nil))
		return w
	}
	html := get("/login").Body.String()
	for _, want := range []string{"/ui/app.css?v=" + assetVersion["app.css"], "/ui/login.js?v=" + assetVersion["login.js"]} {
		if !strings.Contains(html, want) {
			t.Errorf("login page lacks %q", want)
		}
	}
	js := get("/ui/login.js?v=" + assetVersion["login.js"])
	if !strings.Contains(js.Body.String(), "./lib.js?v="+assetVersion["lib.js"]) {
		t.Error("login.js import of lib.js has no version")
	}
	if cc := js.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Errorf("versioned asset Cache-Control = %q", cc)
	}
	if cc := get("/ui/login.js").Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("unversioned asset Cache-Control = %q", cc)
	}
}

// TestRootRedirectsToSettings は、トップを開くと設定の画面へ送ることを確かめる。
func TestRootRedirectsToSettings(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/settings" {
		t.Fatalf("GET / = %d %q", w.Code, w.Header().Get("Location"))
	}
	// トップ以外の知らない道は、そのまま 404
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/nope", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("GET /nope = %d", w.Code)
	}
}

// 埋め込んだフォント（accounts-ui の build の sync で入る .woff2）の一覧
func embeddedFonts(t *testing.T) []string {
	t.Helper()
	entries, err := fs.ReadDir(files, "assets")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".woff2") {
			out = append(out, e.Name())
		}
	}
	return out
}

// フォントは font/woff2 で配り、版（?v=）のない URL は再検証させ、版の付いた URL は1年の immutable にする
func TestFontsServedAsWoff2WithVersionedCache(t *testing.T) {
	h := testHandler(t)
	fonts := embeddedFonts(t)
	if len(fonts) == 0 {
		t.Fatal("フォントが埋め込まれていない（pnpm --filter @kosensai/accounts-ui build で sync される）")
	}
	for _, name := range fonts {
		p := "/ui/" + name
		rec := get(t, h, p, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d", p, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "font/woff2" {
			t.Errorf("%s: Content-Type %q, want font/woff2", p, ct)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("%s: 版なしの Cache-Control %q（再検証させる）", p, cc)
		}
		v := assetVersion[name]
		if v == "" {
			t.Fatalf("%s: 版（?v=）が決まっていない", p)
		}
		ver := get(t, h, p+"?v="+v, nil)
		if cc := ver.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
			t.Errorf("%s?v=: Cache-Control %q（版つきは1年・immutable）", p, cc)
		}
	}
}

// app.css の @font-face の url() は、/ui/NAME?v=版 に書き換わり、埋め込まれたフォントを指す
func TestCSSFontURLsAreVersionedAndEmbedded(t *testing.T) {
	h := testHandler(t)
	body := get(t, h, "/ui/app.css", nil).Body.String()
	if len(embeddedFonts(t)) == 0 {
		t.Fatal("フォントが埋め込まれていない")
	}
	if bare := regexp.MustCompile(`url\(/ui/[a-z0-9-]+\.woff2\)`); bare.MatchString(body) {
		t.Errorf("版（?v=）のないフォントの url() が残っている")
	}
	ref := regexp.MustCompile(`url\(/ui/([a-z0-9-]+\.woff2)\?v=[0-9a-f]+\)`)
	matches := ref.FindAllStringSubmatch(body, -1)
	if len(matches) == 0 {
		t.Fatal("app.css に版つきのフォントの url() がない")
	}
	for _, m := range matches {
		if _, err := fs.Stat(files, "assets/"+m[1]); err != nil {
			t.Errorf("app.css が参照する %s が埋め込まれていない", m[1])
		}
	}
}
