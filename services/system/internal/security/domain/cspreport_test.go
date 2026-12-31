package domain

import (
	"strings"
	"testing"
)

const origin = "https://hr.example"

func TestFromReportingAPI(t *testing.T) {
	items := []map[string]any{
		{"type": "csp-violation", "url": origin + "/admin?token=x", "body": map[string]any{
			"documentURL": origin + "/admin/users?q=山田#top", "effectiveDirective": "script-src-elem",
			"blockedURL": "https://evil.example/x.js?session=abc", "sourceFile": origin + "/assets/a.js?v=1",
			"lineNumber": 12, "disposition": "report", "sample": "alert(document.cookie)",
		}},
		{"type": "deprecation", "body": map[string]any{"id": "x"}},
		{"type": "csp-violation", "body": map[string]any{"documentURL": origin + "/", "effectiveDirective": "script-src", "blockedURL": "chrome-extension://abc/inject.js"}},
		{"type": "csp-violation", "body": map[string]any{"documentURL": "https://other.example/", "effectiveDirective": "script-src", "blockedURL": "inline"}},
		{"type": "csp-violation", "body": map[string]any{"documentURL": origin + "/", "effectiveDirective": "require-trusted-types-for", "blockedURL": "trusted-types-sink", "disposition": "weird"}},
	}
	vs := FromReportingAPI(items, origin)
	if len(vs) != 2 {
		t.Fatalf("%d 件（CSP の違反のうち、拡張機能・ほかのサイトを除いた2件のはず）: %+v", len(vs), vs)
	}
	v := vs[0]
	want := Violation{Disposition: "report", Directive: "script-src-elem", BlockedURL: "https://evil.example/x.js",
		DocumentURL: origin + "/admin/users", SourceFile: origin + "/assets/a.js", Line: 12}
	if v != want {
		t.Errorf("got %+v\nwant %+v", v, want)
	}
	if vs[1].Disposition != "enforce" || vs[1].BlockedURL != "trusted-types-sink" {
		t.Errorf("%+v", vs[1])
	}
}

func TestFromReportingAPILimits(t *testing.T) {
	var items []map[string]any
	for range 50 {
		items = append(items, map[string]any{"type": "csp-violation", "body": map[string]any{
			"documentURL": origin + "/" + strings.Repeat("a", 2000), "effectiveDirective": "img-src", "blockedURL": "data\x00"}})
	}
	vs := FromReportingAPI(items, origin)
	if len(vs) != MaxPerRequest {
		t.Fatalf("%d 件", len(vs))
	}
	if len([]rune(vs[0].DocumentURL)) != maxField || vs[0].BlockedURL != "data" {
		t.Errorf("長さ・制御文字の処理: %d %q", len([]rune(vs[0].DocumentURL)), vs[0].BlockedURL)
	}
}

func TestFromCSPReport(t *testing.T) {
	body := `{"csp-report":{"document-uri":"` + origin + `/login?next=/x","violated-directive":"style-src 'self'",
		"blocked-uri":"inline","source-file":"` + origin + `/","line-number":3,"script-sample":"secret"}}`
	vs := FromCSPReport([]byte(body), origin)
	if len(vs) != 1 {
		t.Fatalf("%+v", vs)
	}
	if vs[0] != (Violation{Disposition: "enforce", Directive: "style-src", BlockedURL: "inline", DocumentURL: origin + "/login", SourceFile: origin + "/", Line: 3}) {
		t.Errorf("%+v", vs[0])
	}
	if FromCSPReport([]byte(`not json`), origin) != nil || FromCSPReport([]byte(`{}`), origin) != nil {
		t.Error("読めない報告を受け付けた")
	}
}
