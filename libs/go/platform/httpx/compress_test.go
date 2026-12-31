package httpx

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

var bigJSON = `{"items":[` + strings.Repeat(`{"name":"高専祭","n":1},`, 200) + `{}]}`

func serveJSON(body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("ETag", `"v1"`)
		_, _ = io.WriteString(w, body)
	})
}

func do(h http.Handler, ae string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "/api/x", nil)
	if ae != "" {
		r.Header.Set("Accept-Encoding", ae)
	}
	w := httptest.NewRecorder()
	Compress(CompressOptions{})(h).ServeHTTP(w, r)
	return w
}

func decode(t *testing.T, enc string, b []byte) string {
	t.Helper()
	switch enc {
	case "zstd":
		d, err := zstd.NewReader(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		out, err := io.ReadAll(d)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	case "gzip":
		g, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		out, err := io.ReadAll(g)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	return string(b)
}

func TestNegotiate(t *testing.T) {
	cases := map[string]string{
		"":                         "",
		"identity":                 "",
		"gzip, deflate, br":        "gzip",
		"gzip, deflate, br, zstd":  "zstd",
		"zstd;q=0, gzip":           "gzip",
		"ZSTD;q=0.5":               "zstd",
		"gzip;q=0":                 "",
		"br":                       "",
		"x-gzip":                   "gzip",
		"zstd ; q=1.0 , gzip;q=.8": "zstd",
	}
	for in, want := range cases {
		if got := negotiate([]string{in}); got != want {
			t.Errorf("%q => %q, want %q", in, got, want)
		}
	}
}

func TestCompressLargeJSON(t *testing.T) {
	for _, enc := range []string{"zstd", "gzip"} {
		ae := "gzip, deflate, br"
		if enc == "zstd" {
			ae += ", zstd"
		}
		w := do(serveJSON(bigJSON), ae)
		if got := w.Header().Get("Content-Encoding"); got != enc {
			t.Fatalf("Content-Encoding = %q, want %q", got, enc)
		}
		if w.Header().Get("Vary") != "Accept-Encoding" {
			t.Errorf("Vary = %q", w.Header().Get("Vary"))
		}
		if w.Header().Get("ETag") != `W/"v1"` {
			t.Errorf("ETag = %q（圧縮したら弱い ETag にする）", w.Header().Get("ETag"))
		}
		if w.Body.Len() >= len(bigJSON) {
			t.Errorf("%s: 小さくなっていない %d >= %d", enc, w.Body.Len(), len(bigJSON))
		}
		if got := decode(t, enc, w.Body.Bytes()); got != bigJSON {
			t.Errorf("%s: 展開した内容が違う", enc)
		}
	}
}

func TestCompressZstdWindowWithinBrowserLimit(t *testing.T) {
	w := do(serveJSON(bigJSON), "zstd")
	var h zstd.Header
	if err := h.Decode(w.Body.Bytes()); err != nil {
		t.Fatal(err)
	}
	if h.WindowSize > 8<<20 {
		t.Fatalf("ウィンドウが 8MB を超えている: %d", h.WindowSize)
	}
}

func TestCompressSkips(t *testing.T) {
	small := do(serveJSON(`{"ok":true}`), "zstd")
	if small.Header().Get("Content-Encoding") != "" || small.Body.String() != `{"ok":true}` {
		t.Error("1KB 未満を圧縮した")
	}
	if small.Header().Get("Vary") != "Accept-Encoding" {
		t.Error("圧縮しない応答にも Vary が要る")
	}
	if small.Header().Get("ETag") != `"v1"` {
		t.Error("圧縮しない応答の ETag を変えた")
	}

	none := do(serveJSON(bigJSON), "")
	if none.Header().Get("Content-Encoding") != "" || none.Body.String() != bigJSON {
		t.Error("Accept-Encoding なしで圧縮した")
	}

	png := do(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(bytes.Repeat([]byte{0}, 4096))
	}), "zstd")
	if png.Header().Get("Content-Encoding") != "" || png.Body.Len() != 4096 {
		t.Error("画像を圧縮した")
	}

	pre := do(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = io.WriteString(w, bigJSON)
	}), "zstd")
	if pre.Header().Get("Content-Encoding") != "gzip" || pre.Body.String() != bigJSON {
		t.Error("既に符号化された応答を二重に圧縮した")
	}

	notModified := do(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotModified)
	}), "zstd")
	if notModified.Code != http.StatusNotModified || notModified.Header().Get("Content-Encoding") != "" {
		t.Error("304 に Content-Encoding を付けた")
	}

	secret := do(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		SkipCompression(r.Context())
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, bigJSON)
	}), "zstd")
	if secret.Header().Get("Content-Encoding") != "" || secret.Body.String() != bigJSON {
		t.Error("SkipCompression が効かない")
	}

	r := httptest.NewRequest("GET", "/api/auth/csrf", nil)
	r.Header.Set("Accept-Encoding", "zstd")
	w := httptest.NewRecorder()
	Compress(CompressOptions{Skip: func(r *http.Request) bool { return strings.HasPrefix(r.URL.Path, "/api/auth/") }})(serveJSON(bigJSON)).ServeHTTP(w, r)
	if w.Header().Get("Content-Encoding") != "" {
		t.Error("Options.Skip が効かない")
	}
}

func TestCompressSniffsBeforeCompressing(t *testing.T) {
	html := "<!doctype html><html><body>" + strings.Repeat("<p>こんにちは</p>", 200) + "</body></html>"
	w := do(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, html)
	}), "gzip")
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("Content-Type = %q（圧縮前の本文から判定する）", ct)
	}
	if decode(t, "gzip", w.Body.Bytes()) != html {
		t.Fatal("展開した内容が違う")
	}
}

func TestCompressManySmallWrites(t *testing.T) {
	w := do(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		for i := 0; i < 500; i++ {
			_, _ = io.WriteString(w, "0123456789\n")
		}
	}), "zstd")
	if w.Header().Get("Content-Encoding") != "zstd" {
		t.Fatal("圧縮されていない")
	}
	if decode(t, "zstd", w.Body.Bytes()) != strings.Repeat("0123456789\n", 500) {
		t.Fatal("展開した内容が違う")
	}
}

// SSE は圧縮せず、1件ずつすぐに届く。
func TestCompressPassesThroughSSE(t *testing.T) {
	sent := make(chan struct{})
	h := Compress(CompressOptions{})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: 1\n\n")
		_ = http.NewResponseController(w).Flush()
		<-sent
	}))
	srv := httptest.NewServer(h)
	defer srv.Close()
	defer close(sent)
	req, _ := http.NewRequest("GET", srv.URL, nil)
	req.Header.Set("Accept-Encoding", "zstd, gzip")
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.Header.Get("Content-Encoding") != "" {
		t.Fatal("SSE を圧縮した")
	}
	line, err := bufio.NewReader(res.Body).ReadString('\n')
	if err != nil || line != "data: 1\n" {
		t.Fatalf("最初のイベントがすぐ届かない: %q %v", line, err)
	}
}

// 中継（ReverseProxy は長さの分からない応答を書くたびに Flush する）を通しても正しく圧縮される。
func TestCompressThroughReverseProxy(t *testing.T) {
	var upstreamAE string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamAE = r.Header.Get("Accept-Encoding")
		w.Header().Set("Content-Type", "application/json")
		for i := 0; i < 10; i++ {
			_, _ = io.WriteString(w, bigJSON[i*len(bigJSON)/10:(i+1)*len(bigJSON)/10])
			w.(http.Flusher).Flush()
		}
	}))
	defer up.Close()
	u, _ := url.Parse(up.URL)
	// 中継の Transport は、Accept-Encoding がないと自分で gzip を求めてしまうので止める（proxy.New と同じ）
	rp := &httputil.ReverseProxy{Transport: &http.Transport{DisableCompression: true}, Rewrite: func(pr *httputil.ProxyRequest) {
		pr.SetURL(u)
		pr.Out.Header.Del("Accept-Encoding")
	}}
	srv := httptest.NewServer(Compress(CompressOptions{})(rp))
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL, nil)
	req.Header.Set("Accept-Encoding", "zstd")
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if upstreamAE != "" {
		t.Errorf("上流に Accept-Encoding が渡った: %q", upstreamAE)
	}
	if res.Header.Get("Content-Encoding") != "zstd" {
		t.Fatalf("Content-Encoding = %q", res.Header.Get("Content-Encoding"))
	}
	if decode(t, "zstd", b) != bigJSON {
		t.Fatal("展開した内容が違う")
	}
}

func BenchmarkCompressJSON(b *testing.B) {
	h := Compress(CompressOptions{})(serveJSON(bigJSON))
	r := httptest.NewRequest("GET", "/api/x", nil)
	r.Header.Set("Accept-Encoding", "zstd")
	b.ReportAllocs()
	for b.Loop() {
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
}
