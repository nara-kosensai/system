package httpx

import (
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/klauspost/compress/zstd"
)

// 応答の圧縮（SPEC-01 §7 の3、19-NFR-06）。圧縮はこの部品の1か所だけで行う。
//   - Accept-Encoding に zstd があれば Zstandard（水準3、ウィンドウ 8MB 以下）、なければ gzip。
//   - 1KB 未満・既に圧縮された形式・SSE・WebSocket・Range の応答は圧縮しない。
//   - 秘密の値と利用者の値の両方を含む応答（BREACH 対策）は、SkipCompression か Options.Skip で素通しにする。

// MinCompressSize より小さい応答は圧縮しない。
const MinCompressSize = 1024

// zstd のウィンドウの上限。ブラウザは 8MB を超えるウィンドウを受け付けない（RFC 9659）。
const zstdWindow = 8 << 20

var zstdEncoders = sync.Pool{New: func() any {
	enc, err := zstd.NewWriter(nil,
		zstd.WithEncoderLevel(zstd.SpeedDefault), // 水準3
		zstd.WithWindowSize(zstdWindow),
		zstd.WithEncoderConcurrency(1),
		zstd.WithLowerEncoderMem(true),
	)
	if err != nil {
		panic(err) // 固定の設定なので起きない
	}
	return enc
}}

var gzipWriters = sync.Pool{New: func() any {
	w, _ := gzip.NewWriterLevel(nil, gzip.DefaultCompression)
	return w
}}

// CompressOptions は圧縮の設定。
type CompressOptions struct {
	// Skip が真を返す要求は圧縮しない（旧 URL のうち、秘密の値を返すもの）。
	Skip func(r *http.Request) bool
}

type skipKey struct{}

// SkipCompression は、この要求の応答を圧縮しないようにする（OpenAPI の x-no-compress）。
// 応答を書き始める前に呼ぶ。Compress の内側でなければ何もしない。
func SkipCompression(ctx context.Context) {
	if p, ok := ctx.Value(skipKey{}).(*bool); ok {
		*p = true
	}
}

// Compress は応答を圧縮するミドルウェア。
func Compress(o CompressOptions) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// WebSocket などのプロトコルの切り替えは素通し（Hijack を妨げない）
			if r.Header.Get("Upgrade") != "" || r.Method == http.MethodHead || (o.Skip != nil && o.Skip(r)) {
				next.ServeHTTP(w, r)
				return
			}
			enc := negotiate(r.Header.Values("Accept-Encoding"))
			// 圧縮するかどうかで内容が変わるので、キャッシュには必ず Vary を伝える
			w.Header().Add("Vary", "Accept-Encoding")
			if enc == "" {
				next.ServeHTTP(w, r)
				return
			}
			skip := new(bool)
			cw := &compressWriter{ResponseWriter: w, enc: enc, skip: skip}
			defer cw.close()
			next.ServeHTTP(cw, r.WithContext(context.WithValue(r.Context(), skipKey{}, skip)))
		})
	}
}

// negotiate は Accept-Encoding から使う符号化を選ぶ（zstd > gzip。q=0 は除く）。どれも使えなければ空。
func negotiate(values []string) string {
	zstdOK, gzipOK := accepted(values)
	switch {
	case zstdOK:
		return "zstd"
	case gzipOK:
		return "gzip"
	}
	return ""
}

func accepted(values []string) (zstdOK, gzipOK bool) {
	for _, v := range values {
		for _, part := range strings.Split(v, ",") {
			name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
			name = strings.ToLower(strings.TrimSpace(name))
			if qZero(params) {
				continue
			}
			switch name {
			case "zstd":
				zstdOK = true
			case "gzip", "x-gzip":
				gzipOK = true
			}
		}
	}
	return zstdOK, gzipOK
}

func qZero(params string) bool {
	for _, p := range strings.Split(params, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(p), "=")
		if ok && strings.EqualFold(strings.TrimSpace(k), "q") {
			q, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
			return err == nil && q == 0
		}
	}
	return false
}

// compressWriter は最初の MinCompressSize バイトを溜めてから、圧縮するかどうかを決める。
type compressWriter struct {
	http.ResponseWriter
	enc  string
	skip *bool

	status      int  // WriteHeader で受け取った値（まだ送っていない）
	wroteHeader bool // 下の ResponseWriter に WriteHeader を送ったか
	decided     bool
	compress    bool
	buf         []byte
	zw          io.WriteCloser
}

func (w *compressWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *compressWriter) WriteHeader(status int) {
	if w.status != 0 || w.wroteHeader {
		return
	}
	if status >= 100 && status < 200 && status != http.StatusSwitchingProtocols {
		w.ResponseWriter.WriteHeader(status) // 103 Early Hints などはそのまま
		return
	}
	w.status = status
	// 本文がないと分かっている応答はすぐに決める
	if !bodyAllowed(status) {
		w.decide(false)
		return
	}
	// 長さが分かっていて小さければ溜めずにすぐ送る
	if cl := w.Header().Get("Content-Length"); cl != "" {
		if n, err := strconv.ParseInt(cl, 10, 64); err == nil && n < MinCompressSize {
			w.decide(false)
		}
	}
	// ストリームは溜めない
	if !w.decided && !w.compressible() {
		w.decide(false)
	}
}

func (w *compressWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	if w.decided {
		if w.compress {
			return w.zw.Write(b)
		}
		return w.ResponseWriter.Write(b)
	}
	w.buf = append(w.buf, b...)
	if len(w.buf) >= MinCompressSize {
		w.decide(true)
		if err := w.flushBuf(); err != nil {
			return 0, err
		}
	}
	return len(b), nil
}

// Flush は溜めた分と圧縮器の中身を送る。SSE は WriteHeader の時点で素通しに決まっている。
// それ以外で決まる前に Flush されるのは長さの分からない応答（中継の chunked など）なので、溜めた分があれば圧縮する。
func (w *compressWriter) Flush() {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	if !w.decided {
		if len(w.buf) == 0 {
			// ReverseProxy は本文の前にもヘッダーだけを Flush する。まだ決められないので何もしない
			return
		}
		// 途中で送り出したい応答は、長さが分からないまま流すので圧縮の対象にする
		w.decide(true)
		_ = w.flushBuf()
	}
	if f, ok := w.zw.(interface{ Flush() error }); ok && w.compress {
		_ = f.Flush()
	}
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

// Hijack は圧縮を始める前だけ通す。
func (w *compressWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if w.decided && w.compress {
		return nil, nil, errors.New("httpx: cannot hijack a response that is being compressed")
	}
	return http.NewResponseController(w.ResponseWriter).Hijack()
}

// decide は圧縮するかどうかを確定し、ヘッダーを送る。want は「量の上では圧縮したい」。
func (w *compressWriter) decide(want bool) {
	if w.decided {
		return
	}
	w.decided = true
	h := w.Header()
	// net/http は Content-Type がなければ最初の本文から判定する。圧縮後のバイト列で判定されないよう、ここで決める
	if h.Get("Content-Type") == "" && len(w.buf) > 0 && bodyAllowed(w.status) {
		h.Set("Content-Type", http.DetectContentType(w.buf))
	}
	w.compress = want && !*w.skip && bodyAllowed(w.status) && w.compressible()
	if w.compress {
		h.Set("Content-Encoding", w.enc)
		h.Del("Content-Length")
		h.Del("Accept-Ranges")
		// 圧縮すると中身のバイト列が変わるので、強い ETag は弱い ETag にする
		if et := h.Get("ETag"); et != "" && !strings.HasPrefix(et, "W/") {
			h.Set("ETag", "W/"+et)
		}
		switch w.enc {
		case "zstd":
			enc := zstdEncoders.Get().(*zstd.Encoder)
			enc.Reset(w.ResponseWriter)
			w.zw = enc
		default:
			gz := gzipWriters.Get().(*gzip.Writer)
			gz.Reset(w.ResponseWriter)
			w.zw = gz
		}
	}
	w.wroteHeader = true
	w.ResponseWriter.WriteHeader(w.status)
}

func (w *compressWriter) flushBuf() error {
	if len(w.buf) == 0 {
		return nil
	}
	b := w.buf
	w.buf = nil
	var err error
	if w.compress {
		_, err = w.zw.Write(b)
	} else {
		_, err = w.ResponseWriter.Write(b)
	}
	return err
}

// close はハンドラが終わったあとに残りを送り、圧縮器をプールへ返す。
func (w *compressWriter) close() {
	if w.status == 0 && len(w.buf) == 0 {
		return // 何も書かれなかった（net/http が 200 を送る）
	}
	if !w.decided {
		w.decide(false) // 1KB に届かなかった
	}
	_ = w.flushBuf()
	if w.zw != nil {
		_ = w.zw.Close()
		switch z := w.zw.(type) {
		case *zstd.Encoder:
			z.Reset(nil)
			zstdEncoders.Put(z)
		case *gzip.Writer:
			z.Reset(io.Discard)
			gzipWriters.Put(z)
		}
		w.zw = nil
	}
}

// compressible は応答のヘッダーから、圧縮してよい種類かを判断する。
func (w *compressWriter) compressible() bool {
	h := w.Header()
	if h.Get("Content-Encoding") != "" || h.Get("Content-Range") != "" || w.status == http.StatusPartialContent {
		return false
	}
	if strings.Contains(strings.ToLower(h.Get("Cache-Control")), "no-transform") {
		return false
	}
	ct := h.Get("Content-Type")
	if ct == "" {
		return true // net/http が中身から判定する。ほとんどは文字の応答
	}
	mt, _, err := mime.ParseMediaType(ct)
	if err != nil {
		return false
	}
	return compressibleType(mt)
}

// compressibleType は文字の形式（と SVG・JSON・JS・WebAssembly）だけを真にする。
// 画像・動画・音声・PDF・ZIP・フォント（woff2 は圧縮済み）、SSE は偽。
func compressibleType(mt string) bool {
	switch {
	case mt == "text/event-stream":
		return false
	case strings.HasPrefix(mt, "text/"):
		return true
	case strings.HasSuffix(mt, "+json"), strings.HasSuffix(mt, "+xml"):
		return true
	}
	switch mt {
	case "application/json", "application/javascript", "application/xml", "application/wasm",
		"application/x-ndjson", "application/manifest+json", "image/svg+xml", "application/geo+json":
		return true
	}
	return false
}

func bodyAllowed(status int) bool {
	return status != http.StatusNoContent && status != http.StatusNotModified && !(status >= 100 && status < 200)
}

// NegotiateEncoding は要求の Accept-Encoding と、用意できる符号化（available）から、返す符号化を選ぶ。
// zstd > gzip の順。どれも使えなければ空（符号化しない）。
func NegotiateEncoding(r *http.Request, available func(enc string) bool) string {
	zstdOK, gzipOK := accepted(r.Header.Values("Accept-Encoding"))
	switch {
	case zstdOK && available("zstd"):
		return "zstd"
	case gzipOK && available("gzip"):
		return "gzip"
	}
	return ""
}
