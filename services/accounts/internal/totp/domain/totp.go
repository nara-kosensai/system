// Package domain は2段階認証（TOTP。SPEC-05）の規則: RFC 6238 のコード、リカバリーコード、登録の状態。
package domain

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" // #nosec G505 -- RFC 6238 の既定の HMAC-SHA1（認証アプリとの互換のため。署名の強さには使わない）
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"strings"
	"time"
)

// 05-FR-01: 6桁・30秒・HMAC-SHA1。検証は前後1ステップを受け付ける。
const (
	Digits     = 6
	Period     = 30 * time.Second
	SkewSteps  = 1
	SecretSize = 20 // 05-FR-02: 160ビット
	// 05-FR-08: 未確定の登録は30分で消す
	PendingTTL = 30 * time.Minute
	// 05-FR-07: 5回失敗で15分止める
	MaxFailures = 5
	LockFor     = 15 * time.Minute
)

var (
	ErrInvalidCode   = errors.New("totp: the code is incorrect")
	ErrReplayed      = errors.New("totp: this code has already been used")
	ErrLocked        = errors.New("totp: too many attempts; please wait a while")
	ErrNotConfigured = errors.New("totp: not registered")
	ErrAlreadyOn     = errors.New("totp: already registered")
	ErrNotFound      = errors.New("totp: not found")
)

// Step は時刻の 30 秒のステップ番号。
func Step(t time.Time) int64 { return t.Unix() / int64(Period/time.Second) }

// Code は RFC 6238 の 6 桁のコード。
func Code(secret []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step)) // #nosec G115 -- step は時刻から作る非負の値
	h := hmac.New(sha1.New, secret)
	h.Write(msg[:])
	sum := h.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", v%1_000_000)
}

// Verify は code が step の前後 SkewSteps の範囲で正しいかを返す。定数時間で比べる。
// 成功したら受け付けたステップを返す。last は最後に受け付けたステップ（05-FR-05 の再利用の防止）。
func Verify(secret []byte, code string, now time.Time, last *int64) (int64, error) {
	if len(code) != Digits {
		return 0, ErrInvalidCode
	}
	cur := Step(now)
	matched := int64(-1)
	for d := -SkewSteps; d <= SkewSteps; d++ {
		s := cur + int64(d)
		if hmac.Equal([]byte(Code(secret, s)), []byte(code)) {
			matched = s // 全候補を比べ切ってから決める（時間差の漏えいを減らす）
		}
	}
	if matched < 0 {
		return 0, ErrInvalidCode
	}
	if last != nil && matched <= *last {
		return 0, ErrReplayed
	}
	return matched, nil
}

// NewSecret は 160 ビットの乱数のシークレットを作る。
func NewSecret() ([]byte, error) {
	b := make([]byte, SecretSize)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}

// Base32 は手入力用のキー（Base32、4文字ずつ空白で区切る）。
func Base32(secret []byte) string {
	s := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret)
	var parts []string
	for len(s) > 4 {
		parts = append(parts, s[:4])
		s = s[4:]
	}
	parts = append(parts, s)
	return strings.Join(parts, " ")
}

// OTPAuthURI は認証アプリに読ませる URI（05-FR-03）。issuer は「高専祭」、表示用 ID はメールなど。
func OTPAuthURI(secret []byte, account string) string {
	label := url.PathEscape("高専祭:" + account)
	q := url.Values{}
	q.Set("secret", base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(secret))
	q.Set("issuer", "高専祭")
	q.Set("digits", fmt.Sprint(Digits))
	q.Set("period", fmt.Sprint(int(Period/time.Second)))
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// リカバリーコードの文字（紛らわしい 0・1・i・l・o を除く）。32 文字 = 5 ビット。
const recoveryAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

// RecoveryCodeCount は1回に作る数（05-FR-08）。
const RecoveryCodeCount = 10

// NewRecoveryCode は xxxx-xxxx の形のリカバリーコードを作る（約 40 ビット）。
func NewRecoveryCode() (string, error) {
	var b [8]byte
	out := make([]byte, 0, 9)
	for i := 0; i < 8; i++ {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(recoveryAlphabet))))
		if err != nil {
			return "", err
		}
		b[i] = recoveryAlphabet[n.Int64()]
		out = append(out, b[i])
		if i == 3 {
			out = append(out, '-')
		}
	}
	return string(out), nil
}

// NormalizeRecoveryCode は入力を比べる形にする（空白・大文字を除く）。
func NormalizeRecoveryCode(s string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), " ", ""))
}

// HashRecoveryCode はリカバリーコードの保存用のハッシュ（SHA-256。05-FR-08）。
func HashRecoveryCode(code string) []byte {
	h := sha256.Sum256([]byte(NormalizeRecoveryCode(code)))
	return h[:]
}
