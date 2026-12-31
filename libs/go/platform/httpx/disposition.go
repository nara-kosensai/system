package httpx

import (
	"strings"
)

// ContentDisposition は Content-Disposition を作る。ASCII の filename は CR・LF・引用符・\ を外し、
// 本来の名前は RFC 5987 の filename* に UTF-8 で入れる。
func ContentDisposition(kind, name string) string {
	var fallback strings.Builder
	for _, r := range name {
		switch {
		case r < 0x20 || r > 0x7e || r == '"' || r == '\\' || r == ';':
			fallback.WriteByte('_')
		default:
			fallback.WriteRune(r)
		}
	}
	fb := fallback.String()
	if fb == "" {
		fb = "file"
	}
	return kind + `; filename="` + fb + `"; filename*=UTF-8''` + rfc5987Escape(name)
}

// rfc5987Escape は RFC 5987 の attr-char 以外をパーセント符号化する（UTF-8 の各バイト）。
func rfc5987Escape(s string) string {
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if isAttrChar(c) {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hexDigits[c>>4])
		b.WriteByte(hexDigits[c&0x0f])
	}
	return b.String()
}

func isAttrChar(c byte) bool {
	switch {
	case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9':
		return true
	}
	return strings.IndexByte("!#$&+-.^_`|~", c) >= 0
}
