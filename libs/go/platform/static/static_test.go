package static

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

var appJS = strings.Repeat("console.log('高専祭');\n", 200)

func writeFile(t *testing.T, p string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// dist はビルドの成果物を模したディレクトリを作る（precompress.mjs と同じ .zst・.gz を置く）。
func dist(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	index := `<!doctype html><html><head><meta property="og:url" content="__SITE_URL__/" /></head><body>` +
		strings.Repeat("<!-- pad -->", 200) + `</body></html>`
	writeFile(t, filepath.Join(d, "index.html"), []byte(index))
	writeFile(t, filepath.Join(d, "assets/app-abc.js"), []byte(appJS))
	enc, _ := zstd.NewWriter(nil)
	writeFile(t, filepath.Join(d, "assets/app-abc.js.zst"), enc.EncodeAll([]byte(appJS), nil))
	var gb bytes.Buffer
	gz := gzip.NewWriter(&gb)
	_, _ = gz.Write([]byte(appJS))
	_ = gz.Close()
	writeFile(t, filepath.Join(d, "assets/app-abc.js.gz"), gb.Bytes())
	writeFile(t, filepath.Join(d, "assets/only-gzip.css"), []byte(appJS))
	writeFile(t, filepath.Join(d, "assets/only-gzip.css.gz"), gb.Bytes())
	writeFile(t, filepath.Join(d, "icon-192.png"), []byte("\x89PNG\r\n\x1a\n"))
	writeFile(t, filepath.Join(d, "sw.js"), []byte("self.x=1"))
	writeFile(t, filepath.Join(d, "manifest.webmanifest"), []byte(`{"name":"hr"}`))
	writeFile(t, filepath.Join(d, ".well-known/microsoft-identity-association.json"), []byte(`{"associatedApplications":[]}`))
	return d
}

func load(t *testing.T) *Site {
	t.Helper()
	s, err := Load(Options{Dir: dist(t), SiteURL: "https://hr.example"})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func get(s http.Handler, p, ae string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", p, nil)
	if ae != "" {
		r.Header.Set("Accept-Encoding", ae)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func TestServesPrecompressedVariants(t *testing.T) {
	s := load(t)
	etags := map[string]string{} // 符号化 → ETag
	for ae, want := range map[string]string{"gzip, deflate, br, zstd": "zstd", "gzip": "gzip", "": "", "br": "", "zstd;q=0, gzip": "gzip"} {
		w := get(s, "/assets/app-abc.js", ae)
		if w.Code != 200 || w.Header().Get("Content-Encoding") != want {
			t.Fatalf("%q: %d %q, want %q", ae, w.Code, w.Header().Get("Content-Encoding"), want)
		}
		if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") {
			t.Errorf("Content-Type = %q", w.Header().Get("Content-Type"))
		}
		if w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
			t.Errorf("Cache-Control = %q", w.Header().Get("Cache-Control"))
		}
		if w.Header().Get("Vary") != "Accept-Encoding" {
			t.Errorf("Vary = %q", w.Header().Get("Vary"))
		}
		if got := decode(t, want, w.Body.Bytes()); got != appJS {
			t.Errorf("%q: 展開した内容が違う", ae)
		}
		etags[want] = w.Header().Get("ETag")
	}
	// 変種ごとに ETag が違う
	if etags["zstd"] == etags["gzip"] || etags["zstd"] == etags[""] || etags["gzip"] == etags[""] {
		t.Errorf("変種の ETag が重なっている: %v", etags)
	}
	// zstd だけを受け付けるなら、gzip しかない変種は使わない
	if w := get(s, "/assets/only-gzip.css", "zstd"); w.Header().Get("Content-Encoding") != "" || w.Body.String() != appJS {
		t.Errorf("受け付けない gzip を返した: %q", w.Header().Get("Content-Encoding"))
	}
	if w := get(s, "/assets/only-gzip.css", "zstd, gzip"); w.Header().Get("Content-Encoding") != "gzip" {
		t.Errorf("gzip の変種を使っていない: %q", w.Header().Get("Content-Encoding"))
	}
}

func TestConditionalRequest(t *testing.T) {
	s := load(t)
	w := get(s, "/assets/app-abc.js", "zstd")
	etag := w.Header().Get("ETag")
	if w2 := get(s, "/assets/app-abc.js", "zstd", "If-None-Match", etag); w2.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match: %d", w2.Code)
	}
	// 別の変種の ETag では 304 にならない
	if w3 := get(s, "/assets/app-abc.js", "gzip", "If-None-Match", etag); w3.Code != 200 {
		t.Fatalf("別の変種の ETag で %d", w3.Code)
	}
}

func TestIndexAndFallback(t *testing.T) {
	s := load(t)
	for _, p := range []string{"/", "/index.html", "/admin/users/12", "/settings/security"} {
		w := get(s, p, "zstd")
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
			t.Fatalf("%s: %d %s", p, w.Code, w.Header().Get("Content-Type"))
		}
		if w.Header().Get("Cache-Control") != "no-cache" || w.Header().Get("Content-Encoding") != "zstd" {
			t.Errorf("%s: Cache-Control=%q Content-Encoding=%q", p, w.Header().Get("Cache-Control"), w.Header().Get("Content-Encoding"))
		}
		html := decode(t, "zstd", w.Body.Bytes())
		if !strings.Contains(html, `content="https://hr.example/"`) || strings.Contains(html, "__SITE_URL__") {
			t.Errorf("%s: __SITE_URL__ が置き換わっていない", p)
		}
	}
	for _, p := range []string{"/assets/missing.js", "/api/unknown", "/.well-known/nothing"} {
		if w := get(s, p, ""); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d（index.html を返してはいけない）", p, w.Code)
		}
	}
	if w := get(s, "/../../etc/passwd", ""); w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Errorf("dist の外を返した: %d", w.Code)
	}
}

func TestOtherFiles(t *testing.T) {
	s := load(t)
	cases := map[string]string{
		"/sw.js":                "text/javascript",
		"/manifest.webmanifest": "application/manifest+json",
		"/icon-192.png":         "image/png",
		"/.well-known/microsoft-identity-association":      "application/json",
		"/.well-known/microsoft-identity-association.json": "application/json",
	}
	for p, ct := range cases {
		w := get(s, p, "zstd")
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), ct) {
			t.Errorf("%s: %d %q", p, w.Code, w.Header().Get("Content-Type"))
		}
		if w.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: Cache-Control=%q", p, w.Header().Get("Cache-Control"))
		}
	}
	r := httptest.NewRequest("POST", "/", nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", w.Code)
	}
}

func TestLoadRequiresIndex(t *testing.T) {
	if _, err := Load(Options{Dir: t.TempDir()}); err == nil {
		t.Fatal("index.html がないのに読めた")
	}
}

func decode(t *testing.T, enc string, b []byte) string {
	t.Helper()
	switch enc {
	case "zstd":
		d, _ := zstd.NewReader(nil)
		defer d.Close()
		out, err := d.DecodeAll(b, nil)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	case "gzip":
		g, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		out, _ := io.ReadAll(g)
		return string(out)
	}
	return string(b)
}

// 利用マニュアル（/manual/）: ディレクトリは index.html、無いパスは SPA ではなく 404、assets は immutable
func TestManual(t *testing.T) {
	d := dist(t)
	writeFile(t, filepath.Join(d, "manual/index.html"), []byte("<!doctype html><title>manual</title>"))
	writeFile(t, filepath.Join(d, "manual/guide/login.html"), []byte("<!doctype html><title>login</title>"))
	writeFile(t, filepath.Join(d, "manual/admin/index.html"), []byte("<!doctype html><title>admin</title>"))
	writeFile(t, filepath.Join(d, "manual/assets/app.abc.js"), []byte("x=1"))
	s, err := Load(Options{Dir: d, SiteURL: "https://hr.example"})
	if err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{
		"/manual/": "<title>manual</title>", "/manual": "<title>manual</title>", "/manual/index.html": "<title>manual</title>",
		"/manual/guide/login.html": "<title>login</title>", "/manual/admin/": "<title>admin</title>",
	} {
		w := get(s, p, "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d %q", p, w.Code, w.Body.String())
		}
	}
	if w := get(s, "/manual/assets/app.abc.js", ""); w.Code != 200 || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("assets: %d %q", w.Code, w.Header().Get("Cache-Control"))
	}
	for _, p := range []string{"/manual/nothing", "/manual/guide/", "/manual/assets/missing.js"} {
		if w := get(s, p, ""); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d（SPA の index.html を返してはいけない）", p, w.Code)
		}
	}
}

// フォント（Vite の出力の /assets/ の .woff2）は font/woff2 で配り、名前に版が入るので1年の immutable にする。
// 圧縮の変種は作らない（woff2 は元から圧縮されている）。CSP の font-src は self で、data: の URI は使わない。
func TestFontsServedAsWoff2WithLongCache(t *testing.T) {
	d := dist(t)
	font := []byte("wOF2-test-bytes")
	writeFile(t, filepath.Join(d, "assets/yakuhanjp-regular-abc12345.woff2"), font)
	s, err := Load(Options{Dir: d, SiteURL: "https://hr.example"})
	if err != nil {
		t.Fatal(err)
	}
	for _, ae := range []string{"", "zstd, gzip, br"} {
		w := get(s, "/assets/yakuhanjp-regular-abc12345.woff2", ae)
		if w.Code != http.StatusOK {
			t.Fatalf("status %d", w.Code)
		}
		if ct := w.Header().Get("Content-Type"); ct != "font/woff2" {
			t.Errorf("Content-Type %q, want font/woff2", ct)
		}
		if cc := w.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
			t.Errorf("Cache-Control %q", cc)
		}
		if ce := w.Header().Get("Content-Encoding"); ce != "" {
			t.Errorf("Content-Encoding %q（フォントは圧縮の変種を使わない）", ce)
		}
		if w.Body.String() != string(font) {
			t.Errorf("body mismatch")
		}
	}
}
