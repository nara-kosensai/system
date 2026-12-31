// Package domain は CSP・Trusted Types の違反報告の規則（SPEC-19 の 19-FR-12）。
package domain

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxBodyBytes は報告の本文の上限。
const MaxBodyBytes = 64 << 10

// MaxPerRequest は1回の要求で集計する報告の上限（それ以上は捨てる）。
const MaxPerRequest = 20

// maxField は保存する値の長さの上限（文字数）。
const maxField = 512

// Violation は集計の単位。同じ値の報告は件数だけ増やす。
// 違反したコードの断片（sample）は入力が混ざりうるので持たない。
type Violation struct {
	Disposition string // enforce | report
	Directive   string // 例: script-src-elem、require-trusted-types-for
	BlockedURL  string // URL（クエリ・フラグメントを除く）か inline・eval・trusted-types-sink などの語
	DocumentURL string // 違反が起きた画面（クエリ・フラグメントを除く）
	SourceFile  string
	Line        int
}

// reportingAPI は application/reports+json の1件（Reporting API）。
type reportingAPI struct {
	Type string `json:"type"`
	Body struct {
		DocumentURL        string `json:"documentURL"`
		EffectiveDirective string `json:"effectiveDirective"`
		BlockedURL         string `json:"blockedURL"`
		SourceFile         string `json:"sourceFile"`
		LineNumber         int    `json:"lineNumber"`
		Disposition        string `json:"disposition"`
	} `json:"body"`
}

// legacyReport は application/csp-report（report-uri）の形。
type legacyReport struct {
	Report struct {
		DocumentURI        string `json:"document-uri"`
		ViolatedDirective  string `json:"violated-directive"`
		EffectiveDirective string `json:"effective-directive"`
		BlockedURI         string `json:"blocked-uri"`
		SourceFile         string `json:"source-file"`
		LineNumber         int    `json:"line-number"`
		Disposition        string `json:"disposition"`
	} `json:"csp-report"`
}

// FromReportingAPI は Reporting API の報告（JSON の配列を1件ずつ読んだもの）から、CSP の違反だけを取り出す。
// ownOrigin と違う画面の報告、拡張機能が起こした違反は捨てる。
func FromReportingAPI(items []map[string]any, ownOrigin string) []Violation {
	var out []Violation
	for _, it := range items {
		if len(out) >= MaxPerRequest {
			break
		}
		b, err := json.Marshal(it)
		if err != nil {
			continue
		}
		var r reportingAPI
		if json.Unmarshal(b, &r) != nil || r.Type != "csp-violation" {
			continue
		}
		v, ok := normalize(Violation{
			Disposition: r.Body.Disposition,
			Directive:   r.Body.EffectiveDirective,
			BlockedURL:  r.Body.BlockedURL,
			DocumentURL: r.Body.DocumentURL,
			SourceFile:  r.Body.SourceFile,
			Line:        r.Body.LineNumber,
		}, ownOrigin)
		if ok {
			out = append(out, v)
		}
	}
	return out
}

// FromCSPReport は report-uri の報告（1件）を読む。形が違えば空。
func FromCSPReport(body []byte, ownOrigin string) []Violation {
	var r legacyReport
	if json.Unmarshal(body, &r) != nil {
		return nil
	}
	dir := r.Report.EffectiveDirective
	if dir == "" {
		// 古いブラウザは violated-directive に「指令 値…」を入れる
		dir, _, _ = strings.Cut(r.Report.ViolatedDirective, " ")
	}
	v, ok := normalize(Violation{
		Disposition: r.Report.Disposition,
		Directive:   dir,
		BlockedURL:  r.Report.BlockedURI,
		DocumentURL: r.Report.DocumentURI,
		SourceFile:  r.Report.SourceFile,
		Line:        r.Report.LineNumber,
	}, ownOrigin)
	if !ok {
		return nil
	}
	return []Violation{v}
}

// extensionSchemes は拡張機能のスキーム。拡張機能が起こした違反は私たちの画面の問題ではないので捨てる。
var extensionSchemes = []string{"chrome-extension:", "moz-extension:", "safari-extension:", "safari-web-extension:", "ms-browser-extension:", "edge-extension:"}

func fromExtension(u string) bool {
	l := strings.ToLower(u)
	for _, s := range extensionSchemes {
		if strings.HasPrefix(l, s) {
			return true
		}
	}
	return false
}

func normalize(v Violation, ownOrigin string) (Violation, bool) {
	if fromExtension(v.BlockedURL) || fromExtension(v.SourceFile) || fromExtension(v.DocumentURL) {
		return Violation{}, false
	}
	v.DocumentURL = stripURL(v.DocumentURL)
	if v.Directive == "" || v.DocumentURL == "" {
		return Violation{}, false
	}
	// ほかのサイトの画面からの報告（なりすましの投稿）は数えない
	if ownOrigin != "" && v.DocumentURL != ownOrigin && !strings.HasPrefix(v.DocumentURL, ownOrigin+"/") {
		return Violation{}, false
	}
	switch v.Disposition {
	case "enforce", "report":
	default:
		v.Disposition = "enforce"
	}
	v.Directive = clean(strings.ToLower(v.Directive))
	v.BlockedURL = stripURL(v.BlockedURL)
	v.SourceFile = stripURL(v.SourceFile)
	if v.Line < 0 || v.Line > 1_000_000 {
		v.Line = 0
	}
	return v, true
}

// stripURL はクエリとフラグメントを除き、制御文字を除いて長さを切る（個人情報・トークンを残さない）。
func stripURL(u string) string {
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		u = u[:i]
	}
	return clean(u)
}

func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if utf8.RuneCountInString(s) > maxField {
		s = string([]rune(s)[:maxField])
	}
	return s
}
