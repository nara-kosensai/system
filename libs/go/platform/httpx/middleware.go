package httpx

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Middleware は http.Handler を包む。
type Middleware func(http.Handler) http.Handler

// Chain は mws を外から順に適用する（Chain(h, a, b) は a(b(h))）。
func Chain(h http.Handler, mws ...Middleware) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

type ridKey struct{}

// RequestID は ctx のリクエスト ID を返す。
func RequestID(ctx context.Context) string {
	s, _ := ctx.Value(ridKey{}).(string)
	return s
}

// WithRequestID は X-Request-Id（外から来た値は形式を検査してから使う）を ctx と応答に付ける。
func WithRequestID() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := r.Header.Get("X-Request-Id")
			if !validRequestID(id) {
				b := make([]byte, 12)
				_, _ = rand.Read(b)
				id = hex.EncodeToString(b)
			}
			r.Header.Set("X-Request-Id", id) // 中継先にも同じ ID を渡す
			w.Header().Set("X-Request-Id", id)
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ridKey{}, id)))
		})
	}
}

func validRequestID(s string) bool {
	if len(s) < 8 || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !(c == '-' || c == '_' || c < unicode.MaxASCII && (unicode.IsLetter(c) || unicode.IsDigit(c))) {
			return false
		}
	}
	return true
}

// statusWriter は状態コードと書いたバイト数を覚える。Flush・Hijack・Unwrap を通す（SSE・WebSocket の中継のため）。
type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (w *statusWriter) WriteHeader(s int) {
	if w.status == 0 {
		w.status = s
	}
	w.ResponseWriter.WriteHeader(s)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += int64(n)
	return n, err
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Recover は panic を 500 にし、スタックをログに出す。
func Recover(log *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if v := recover(); v != nil {
					if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
						panic(v)
					}
					log.ErrorContext(r.Context(), "panic", "value", v, "stack", string(debug.Stack()), "request_id", RequestID(r.Context()))
					WriteProblem(w, r, http.StatusInternalServerError, "internal", "something went wrong on the server", "")
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// AccessLog は1要求1行のログを出す。パスの制御文字は除き、クエリは出さない（個人情報を含みうる）。
func AccessLog(log *slog.Logger, slow time.Duration) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			sw := &statusWriter{ResponseWriter: w}
			next.ServeHTTP(sw, r)
			d := time.Since(start)
			if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
				return
			}
			lvl := slog.LevelInfo
			if sw.status >= 500 || d >= slow {
				lvl = slog.LevelWarn
			}
			log.LogAttrs(r.Context(), lvl, "http",
				slog.String("request_id", RequestID(r.Context())),
				slog.String("method", r.Method),
				slog.String("path", LogSafe(RedactPath(r.URL.Path), 200)),
				slog.Int("status", sw.status),
				slog.Int64("bytes", sw.bytes),
				slog.Float64("ms", float64(d.Microseconds())/1000))
		})
	}
}

// secretPathPrefixes は、続く1つの区切りが秘密の値（来場者の注文のトークンなど）の経路。ログでは伏せる。
var secretPathPrefixes = []string{"/api/v1/pos/public/orders/"}

// RedactPath は経路の中の秘密の値を「*」に置き換える。
func RedactPath(p string) string {
	for _, pre := range secretPathPrefixes {
		if rest, ok := strings.CutPrefix(p, pre); ok {
			if i := strings.IndexByte(rest, '/'); i >= 0 {
				return pre + "*" + rest[i:]
			}
			return pre + "*"
		}
	}
	return p
}

// LogSafe は外から来た値をログに出せる形にする（制御文字を除き、長さを切る。既存の logSafe の移植）。
func LogSafe(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	if len(s) > max {
		s = s[:max] + "…"
	}
	return s
}

// SecurityHeaders はセキュリティヘッダーを付ける（SPEC-19）。
func SecurityHeaders() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ApplySecurityHeaders(w.Header())
			next.ServeHTTP(w, r)
		})
	}
}

// SecurityHeadersWithOrigins は SecurityHeaders に、別オリジン（配信の口・R2）を足した CSP を付ける（11-FR-54）。
func SecurityHeadersWithOrigins(x CSPOrigins) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ApplySecurityHeadersWithOrigins(w.Header(), x)
			next.ServeHTTP(w, r)
		})
	}
}

// SecurityHeadersWithCSP は、口ごとの CSP を付けるセキュリティヘッダー（POS の口など）。
func SecurityHeadersWithCSP(csp string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ApplySecurityHeadersWithCSP(w.Header(), csp)
			next.ServeHTTP(w, r)
		})
	}
}

// BodyLimit は本文の上限を超えたら 413 にする。
func BodyLimit(max int64) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ContentLength > max {
				WriteProblem(w, r, http.StatusRequestEntityTooLarge, "too-large", "the submitted content is too large", "")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, max)
			next.ServeHTTP(w, r)
		})
	}
}

// BodyLimitFor は、要求ごとに本文の上限を決めて超えたら 413 にする。
// 名簿の取込のように大きい本文を許すものは limitFor で上限を上げる（SPEC-19 19-FR-21・23）。
func BodyLimitFor(limitFor func(r *http.Request) int64) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			max := limitFor(r)
			if r.ContentLength > max {
				WriteProblem(w, r, http.StatusRequestEntityTooLarge, "too-large", "the submitted content is too large", "")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, max)
			next.ServeHTTP(w, r)
		})
	}
}

// SameOrigin は状態を変える要求を、自分のオリジンからのものだけ通す（CSRF 対策。SPEC-19 19-FR-20）。
// 規則: Sec-Fetch-Site が same-origin か none、Origin があれば自分のオリジン。
// exempt のパス（ブラウザが自分で送る違反報告の受け口など）は検査しない。
func SameOrigin(ownOrigin string, exempt ...string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				next.ServeHTTP(w, r)
				return
			}
			for _, p := range exempt {
				if r.URL.Path == p {
					next.ServeHTTP(w, r)
					return
				}
			}
			if s := r.Header.Get("Sec-Fetch-Site"); s != "" && s != "same-origin" && s != "none" {
				WriteProblem(w, r, http.StatusForbidden, "forbidden-origin", "requests from other sites are not accepted", "")
				return
			}
			// Sec-Fetch-Site がないときは、Origin が自分のオリジンと一致することを要る（19-FR-20）
			if r.Header.Get("Sec-Fetch-Site") == "" && r.Header.Get("Origin") != ownOrigin {
				WriteProblem(w, r, http.StatusForbidden, "forbidden-origin", "requests from other sites are not accepted", "")
				return
			}
			if o := r.Header.Get("Origin"); o != "" && o != ownOrigin {
				WriteProblem(w, r, http.StatusForbidden, "forbidden-origin", "requests from other sites are not accepted", "")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// JSONOnly は、本文のある状態を変える要求を JSON だけに限る（CSRF の二段目。SPEC-19 19-FR-20）。
// 本文を JSON 以外で送るパス（ファイルの中身・違反報告）は exempt に入れる。
func JSONOnly(exempt ...string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				next.ServeHTTP(w, r)
				return
			}
			if slices.Contains(exempt, r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			if hasBody(r) {
				mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
				if err != nil || mt != "application/json" {
					WriteProblem(w, r, http.StatusUnsupportedMediaType, "unsupported-media-type", "the body must be JSON", "")
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// hasBody は、要求に本文があるかを返す。
// Cloudflare Tunnel を通ると、本文のない POST・PUT も長さが不明（ContentLength が -1）で届く。
// そのときは1バイトだけ読んで確かめ、読んだ分は戻す。
func hasBody(r *http.Request) bool {
	if r.ContentLength == 0 || r.Body == nil || r.Body == http.NoBody {
		return false
	}
	if r.ContentLength > 0 {
		return true
	}
	body := r.Body
	br := bufio.NewReaderSize(body, 16)
	if _, err := br.Peek(1); errors.Is(err, io.EOF) {
		_ = body.Close()
		r.Body, r.ContentLength = http.NoBody, 0
		return false
	}
	r.Body = struct {
		io.Reader
		io.Closer
	}{br, body}
	return true
}

// NoStore は Cache-Control のない API の応答をキャッシュさせない（個人情報を含むため）。
func NoStore() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if w.Header().Get("Cache-Control") == "" {
				w.Header().Set("Cache-Control", "no-store")
			}
			next.ServeHTTP(w, r)
		})
	}
}
