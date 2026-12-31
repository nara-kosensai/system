package domain

import "strings"

// Surname は表示名（「姓 名」）の名字だけを返す（10-FR-72）。空白は半角も全角も区切りとみる。
// 区切りがなくて名字を決められない名前は、氏名の全部を見せないように、先頭の一文字だけを返す。
func Surname(displayName string) string {
	f := strings.Fields(displayName)
	switch len(f) {
	case 0:
		return ""
	case 1:
		return string([]rune(f[0])[:1]) + "…"
	}
	return f[0]
}
