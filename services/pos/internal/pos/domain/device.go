package domain

import (
	"strings"
	"time"
	"unicode/utf8"
)

// Purpose は共用端末の用途（21-FR-03）。
type Purpose string

const (
	PurposeRegister Purpose = "register" // レジ: 注文・品切れ
	PurposeKitchen  Purpose = "kitchen"  // キッチン: 一覧・調理の状態・品切れ
	PurposeDisplay  Purpose = "display"  // 呼び出し表示: できあがりの番号だけ
	PurposeSignage  Purpose = "signage"  // サイネージ: 今日の売れた数だけ（金額は出さない。21-FR-63）
)

// Valid は用途の値か。
func (p Purpose) Valid() bool {
	return p == PurposeRegister || p == PurposeKitchen || p == PurposeDisplay || p == PurposeSignage
}

// 端末の登録の決まり（21-FR-03）。
const (
	PairingTTL      = 10 * time.Minute   // 登録コードの有効期間（1回限り）
	DeviceMaxAge    = 7 * 24 * time.Hour // 端末の Cookie の最長
	PairingAttempts = 10                 // IP ごとの10分あたりのコードの試行
	MaxDevicesShop  = 20                 // 1店舗の有効な端末
)

// NormalizeDeviceName は端末の名前（1〜30文字）を整える。
func NormalizeDeviceName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > 30 {
		return "", ErrInvalid
	}
	return s, nil
}

// NormalizePairingCode は入力された登録コード（6桁の数字。空白・ハイフンは無視）を整える。
func NormalizePairingCode(s string) (string, bool) {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= '０' && r <= '９':
			b.WriteRune('0' + (r - '０'))
		case r == ' ' || r == '-' || r == '　':
		default:
			return "", false
		}
	}
	c := b.String()
	return c, len(c) == 6
}
