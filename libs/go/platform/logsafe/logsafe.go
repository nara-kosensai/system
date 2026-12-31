// Package logsafe はログに出す値を安全にする（SPEC-19 19-FR-22）。外部由来の値から制御文字を除き、長さを切る。
// 秘密情報（トークン・秘密・パスワード・Cookie・コード）の属性は、値を伏せる。
package logsafe

import (
	"log/slog"
	"strings"
)

// MaxLen はログの値の長さの上限（文字数）。
const MaxLen = 200

// Redacted は伏せた値。
const Redacted = "[redacted]"

// secretKeys は、この語を含む属性名の値を伏せる（小文字で比べる）。
var secretKeys = []string{"token", "secret", "password", "passwd", "cookie", "authorization", "otp", "recovery"}

// Safe は外部由来の文字列から制御文字（改行・タブ・Unicode の行区切り）を '?' にし、長さを切る。
func Safe(v string) string {
	r := []rune(v)
	for i, c := range r {
		if c < 0x20 || (c >= 0x7f && c <= 0x9f) || c == 0x2028 || c == 0x2029 {
			r[i] = '?'
		}
	}
	if len(r) > MaxLen {
		r = r[:MaxLen]
	}
	return string(r)
}

// ReplaceAttr は slog の HandlerOptions.ReplaceAttr として使う。
// 秘密情報の名前の属性は伏せ、文字列の値は Safe を通す。
func ReplaceAttr(_ []string, a slog.Attr) slog.Attr {
	key := strings.ToLower(a.Key)
	for _, s := range secretKeys {
		if strings.Contains(key, s) {
			return slog.String(a.Key, Redacted)
		}
	}
	if a.Value.Kind() == slog.KindString {
		return slog.String(a.Key, Safe(a.Value.String()))
	}
	return a
}
