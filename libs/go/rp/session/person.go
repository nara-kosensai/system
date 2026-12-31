// Package session は Kosensai ID でログインした人のセッションの決まり（要素・保証レベル・期限・再認証・ログインできる人）を持つ。
// KOS（services/system）と POS（services/pos）が同じ決まりを使う。標準ライブラリだけに依存する。
package session

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"time"
)

// NewToken は32バイトの乱数のトークンと、その SHA-256 を返す。
func NewToken() (string, []byte) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	tok := base64.RawURLEncoding.EncodeToString(b)
	return tok, HashToken(tok)
}

// HashToken は Cookie の値から DB のキーを作る。
func HashToken(tok string) []byte {
	h := sha256.Sum256([]byte(tok))
	return h[:]
}

// Factor は本人確認の手段の1回分（SPEC-03 §3）。
type Factor string

const (
	// 要素の名前は操作の x-step-up（OpenAPI）と Kosensai ID の amr に合わせる。ログインの手段は Kosensai ID が持つ
	FactorPasskey Factor = "passkey"
	FactorTOTP    Factor = "totp"
	FactorDev     Factor = "dev" // 開発用ログイン（本番では使えない）
)

// AMR は RFC 8176 の値（OIDC の amr に出す）。
func (f Factor) AMR() string {
	switch f {
	case FactorPasskey:
		return "hwk" // 端末に紐づく鍵 + 生体・PIN（UV）
	case FactorTOTP:
		return "otp"
	}
	return string(f)
}

// AAL は保証レベル。
type AAL string

const (
	AAL1 AAL = "aal1"
	AAL2 AAL = "aal2"
)

// AALOf は満たした要素から保証レベルを決める。パスキー（UV 必須）は単独で aal2、他は2要素で aal2。
func AALOf(factors []Factor) AAL {
	if slices.Contains(factors, FactorPasskey) {
		return AAL2
	}
	distinct := map[Factor]bool{}
	for _, f := range factors {
		if f != FactorDev {
			distinct[f] = true
		}
	}
	if len(distinct) >= 2 {
		return AAL2
	}
	return AAL1
}

// FederationMicrosoft は学校の Microsoft の連携の提供元の名前（kosensai:federations の値。10-FR-73）
const FederationMicrosoft = "microsoft"

// Status はアカウントの状態（03-FR-01）。
type Status string

const (
	StatusInvited   Status = "invited"
	StatusActive    Status = "active"
	StatusSuspended Status = "suspended"
	StatusDormant   Status = "dormant"
	StatusWithdrawn Status = "withdrawn" // 退会（Kosensai ID から account.withdrawn が届いた）
)

// Affiliation は所属の区分。
type Affiliation string

const (
	AffiliationStudent  Affiliation = "student"
	AffiliationTeacher  Affiliation = "teacher"
	AffiliationExternal Affiliation = "external"
)

// Person は認証の主体。
type Person struct {
	ID          [16]byte
	LegacyID    *int32
	Email       string
	DisplayName string
	Affiliation Affiliation
	Status      Status
	IsAdmin     bool
	AdminSince  *time.Time
}

var (
	ErrLoginFailed = errors.New("identity: cannot sign in")
	ErrInactive    = errors.New("identity: account is not active")
	ErrNotFound    = errors.New("identity: not found")
)

// AnonymisedEmailPrefix と AnonymisedEmailSuffix は、退会の匿名化（19-FR-64）で書く宛先の形
const (
	AnonymisedEmailPrefix = "withdrawn-"
	AnonymisedEmailSuffix = "@invalid"
)

// CanLogin はログインできるかを返す（03-FR-01, 03-FR-02）。activated は既存のアクティベートの判定の結果。
func (p *Person) CanLogin(activated bool) error {
	if p.Status != StatusActive {
		return ErrInactive
	}
	if !p.IsAdmin && !activated {
		return ErrInactive
	}
	return nil
}

// Anonymised は退会で匿名化された人か（宛先が匿名化の形のとき。19-FR-64）
func (p *Person) Anonymised() bool {
	return strings.HasPrefix(p.Email, AnonymisedEmailPrefix) && strings.HasSuffix(p.Email, AnonymisedEmailSuffix)
}
