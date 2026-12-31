package app

import (
	"crypto/rand"
	"encoding/base64"
	"strings"
)

func normalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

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
