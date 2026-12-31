package app

import (
	"crypto/rand"
	"encoding/base64"
	"strings"
)

func normalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// DeviceLabel は User-Agent から、セッションの一覧に出す短い表示名を作る（細かい版は持たない）。
func DeviceLabel(ua string) string {
	os := ""
	switch {
	case strings.Contains(ua, "iPhone"):
		os = "iPhone"
	case strings.Contains(ua, "iPad"):
		os = "iPad"
	case strings.Contains(ua, "Android"):
		os = "Android"
	case strings.Contains(ua, "Windows"):
		os = "Windows"
	case strings.Contains(ua, "Mac OS X"), strings.Contains(ua, "Macintosh"):
		os = "Mac"
	case strings.Contains(ua, "CrOS"):
		os = "ChromeOS"
	case strings.Contains(ua, "Linux"):
		os = "Linux"
	}
	br := ""
	switch {
	case strings.Contains(ua, "Edg/"):
		br = "Edge"
	case strings.Contains(ua, "Firefox/"):
		br = "Firefox"
	case strings.Contains(ua, "Chrome/"):
		br = "Chrome"
	case strings.Contains(ua, "Safari/"):
		br = "Safari"
	}
	switch {
	case os != "" && br != "":
		return br + " / " + os
	case os != "" || br != "":
		return br + os
	}
	return "不明な端末"
}

// isDomainAllowed は許可ドメインの判定（Hono の isDomainAllowed と同じ）。
// `*.example.jp` はサブドメイン（example.jp 自身は含まない）、それ以外は完全一致。
func isDomainAllowed(domain string, allowed []string) bool {
	for _, a := range allowed {
		if strings.HasPrefix(a, "*.") {
			if len(domain) > len(a)-1 && strings.HasSuffix(domain, a[1:]) {
				return true
			}
		} else if domain == a {
			return true
		}
	}
	return false
}

func containsString(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func randomString() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// safeReturnTo は戻り先を同じオリジンのパスに限る（オープンリダイレクトを防ぐ）。
func safeReturnTo(p string) string {
	if p == "" || !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.HasPrefix(p, "/\\") || strings.ContainsAny(p, "\r\n") {
		return "/"
	}
	return p
}

// logSafe はログに出す外部由来の値から制御文字を除き、長さを切る（Hono の logSafe と同じ）。
func logSafe(v string) string {
	r := []rune(v)
	for i, c := range r {
		if c < 0x20 || (c >= 0x7f && c <= 0x9f) || c == 0x2028 || c == 0x2029 {
			r[i] = '?'
		}
	}
	if len(r) > 200 {
		r = r[:200]
	}
	return string(r)
}
