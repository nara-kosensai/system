// Package shortcode は、人が手で入力する短いコード（招待コード）を作り、入力の揺れをそろえ、ハッシュにする。
package shortcode

import (
	"crypto/rand"
	"crypto/sha256"
	"math/big"
	"strings"
	"unicode"
)

// alphabet は読み間違えやすい文字（0・O・1・I・L）を除いたもの（31 文字）。
const alphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

// New は n 文字のコードを乱数で作る。平文は返すときだけ使い、保存しない。
func New(n int) (string, error) {
	var b strings.Builder
	limit := big.NewInt(int64(len(alphabet)))
	for range n {
		i, err := rand.Int(rand.Reader, limit)
		if err != nil {
			return "", err
		}
		b.WriteByte(alphabet[i.Int64()])
	}
	return b.String(), nil
}

// Normalize は入力の揺れ（小文字・全角・空白・ハイフン）をそろえる。
func Normalize(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '！' && r <= '～' { // 全角の英数字と記号（日本語入力のまま打ったとき）
			r -= '！' - '!'
		}
		if r == '-' || r == 'ー' || r == '−' || unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToUpper(r)
	}, s)
}

// Hash はそろえたコードの SHA-256（保存と照合に使うのはこれだけ）。
func Hash(code string) []byte {
	h := sha256.Sum256([]byte(Normalize(code)))
	return h[:]
}
