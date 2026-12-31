package httpx

import (
	"net/http"
	"strings"
)

// CSPOrigins は CSP に足す別オリジン（配信の口の files.nara-kosensai.com と、R2 のエンドポイント。SPEC-11 11-FR-54・50）。
// 空なら CSP は今のまま。設定されたときだけ、img-src・frame-src・connect-src に足す。
type CSPOrigins struct {
	Img     []string // サムネイルなど <img> で読む別オリジン
	Frame   []string // PDF の見本を枠で出す別オリジン
	Connect []string // ブラウザが直接送る先（R2 への PUT）
	Form    []string // フォームの送り先（ログインの提供元の origin。Entra の authority など。既定の Microsoft の origin に足す）
}

// reportDirectives は違反の送り先（19-FR-12）。report-to は Reporting API、report-uri は report-to に対応しないブラウザ向け。
const reportDirectives = "report-to csp; report-uri /api/v1/reports"

// reportingEndpoints は Reporting-Endpoints の値（report-to csp の送り先）。
const reportingEndpoints = `csp="/api/v1/reports"`

// enforcedCSPWith は今の SPA（web/dist）と互換の CSP に x を足したもの（02-FR-06）。
// MapLibre が style 属性と blob: の Worker を使うため、style-src に 'unsafe-inline' が残る。
func enforcedCSPWith(x CSPOrigins) string {
	d := []string{
		"default-src 'self'",
		"img-src " + sources("'self' data: blob:", x.Img),
	}
	if len(x.Frame) > 0 {
		d = append(d, "frame-src "+sources("'self'", x.Frame))
	}
	if len(x.Connect) > 0 {
		d = append(d, "connect-src "+sources("'self'", x.Connect))
	}
	d = append(d,
		"worker-src 'self' blob:",
		"style-src 'self' 'unsafe-inline'",
		"object-src 'none'",
		"base-uri 'self'",
		"frame-ancestors 'none'",
		"form-action "+formActionSources(x),
		reportDirectives,
	)
	return strings.Join(d, "; ")
}

// targetCSPWith は SPEC-19 の目標の CSP に x を足したもの。違反0を確かめるまで Report-Only で出す（19-FR-11）。
func targetCSPWith(x CSPOrigins) string {
	return strings.Join([]string{
		"default-src 'self'",
		"script-src 'self'",
		"style-src 'self'",
		"img-src " + sources("'self' data: blob:", x.Img),
		"frame-src " + sources("'self'", x.Frame),
		"worker-src 'self' blob:",
		"connect-src " + sources("'self'", x.Connect),
		"object-src 'none'",
		"base-uri 'none'",
		"frame-ancestors 'none'",
		"form-action " + formActionSources(x),
		"require-trusted-types-for 'script'",
		reportDirectives,
	}, "; ")
}

// formActionSources は form-action の並び（既定の Microsoft の origin に、x.Form を足す）。
func formActionSources(x CSPOrigins) string {
	return sources("'self' https://login.microsoftonline.com", x.Form)
}

// sources は既定の並びに別オリジンを足す（重複は除く）。
func sources(base string, extra []string) string {
	seen := map[string]bool{}
	var out []string
	for _, s := range append(strings.Fields(base), extra...) {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

// 使わないブラウザ機能を止め、パスキーと FedCM だけを自分に許す（SPEC-19 §3-2）。
const permissionsPolicy = "camera=(), microphone=(), geolocation=(), payment=(), usb=(), " +
	"publickey-credentials-get=(self), publickey-credentials-create=(self), identity-credentials-get=(self)"

// RobotsNoIndex は X-Robots-Tag の値（19-FR-16）。検索結果に出さない。HTML だけでなく PDF・画像にも効く。
// robots.txt の Disallow は使わない（クローラーがこの値を読めなくなり、URL だけが検索結果に残りうる）。
const RobotsNoIndex = "noindex"

// securityHeaderNames は ApplySecurityHeaders が設定するヘッダーの名前。
var securityHeaderNames = []string{
	"Content-Security-Policy", "Content-Security-Policy-Report-Only", "Strict-Transport-Security", "X-Frame-Options",
	"X-Content-Type-Options", "Referrer-Policy", "Cross-Origin-Opener-Policy", "Cross-Origin-Resource-Policy",
	"Origin-Agent-Cluster", "X-Permitted-Cross-Domain-Policies", "X-DNS-Prefetch-Control", "X-XSS-Protection", "Permissions-Policy",
	"Reporting-Endpoints", "X-Robots-Tag",
}

// ClearSecurityHeaders はセキュリティヘッダーを消す。中継で上流の応答のヘッダーを足す前に呼び、二重に付くのを防ぐ。
func ClearSecurityHeaders(h http.Header) {
	for _, k := range securityHeaderNames {
		h.Del(k)
	}
}

// ApplySecurityHeaders はセキュリティヘッダーを設定する（既にある値は上書きする）。
// すべての応答に使う。
func ApplySecurityHeaders(h http.Header) { ApplySecurityHeadersWithOrigins(h, CSPOrigins{}) }

// ApplySecurityHeadersWithOrigins は ApplySecurityHeaders と同じ値を入れ、CSP に別オリジン x を足す。
func ApplySecurityHeadersWithOrigins(h http.Header, x CSPOrigins) {
	h.Set("Content-Security-Policy", enforcedCSPWith(x))
	h.Set("Content-Security-Policy-Report-Only", targetCSPWith(x))
	h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer") // 旧サーバーと同じ（SPEC-19 の値より厳しい）
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Origin-Agent-Cluster", "?1")
	h.Set("X-Permitted-Cross-Domain-Policies", "none")
	h.Set("X-DNS-Prefetch-Control", "off")
	h.Set("X-XSS-Protection", "0")
	h.Set("Permissions-Policy", permissionsPolicy)
	h.Set("Reporting-Endpoints", reportingEndpoints)
	h.Set("X-Robots-Tag", RobotsNoIndex)
}

// ApplySecurityHeadersWithCSP は ApplySecurityHeaders と同じ値を入れ、CSP だけを csp に替える。
// 報告用の Report-Only は付けない（口ごとに決める CSP を、そのまま強制する。SPEC-21 21-FR-95）。
func ApplySecurityHeadersWithCSP(h http.Header, csp string) {
	ApplySecurityHeaders(h)
	h.Set("Content-Security-Policy", csp)
	h.Del("Content-Security-Policy-Report-Only")
}
