// Package domain は ID 基盤の規則（SPEC-03）を持つ。標準ライブラリだけに依存する。
package domain

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Factor は本人確認の手段の1回分（SPEC-03 §3）。
type Factor string

const (
	FactorPasskey      Factor = "passkey"
	FactorMicrosoft    Factor = "microsoft"
	FactorGoogle       Factor = "google"
	FactorGitHub       Factor = "github"
	FactorTOTP         Factor = "totp"
	FactorRecoveryCode Factor = "recovery_code"
	// FactorMFA は Entra が ID トークンの amr に "mfa" を入れたときの、Microsoft での多要素の確認（RFC 8176）。
	// 単独では2要素の確認の代わりになる（AALOf で aal2）。amr がないときは出さない（一つの要素として扱う）
	FactorMFA Factor = "mfa"
	FactorDev Factor = "dev" // 開発用ログイン（本番では使えない）
)

// AMR は RFC 8176 の値（OIDC の amr に出す）。
func (f Factor) AMR() string {
	switch f {
	case FactorPasskey:
		return "hwk" // 端末に紐づく鍵 + 生体・PIN（UV）
	case FactorMicrosoft, FactorGoogle, FactorGitHub:
		return "fed"
	case FactorTOTP:
		return "otp"
	case FactorRecoveryCode:
		return "rc" // リカバリーコード（SPEC-05 05-FR-11。独自の値）
	}
	return string(f)
}

// AAL は保証レベル。
type AAL string

const (
	AAL1 AAL = "aal1"
	AAL2 AAL = "aal2"
)

// IsFederated は外部の ID（SSO）の要素か。
func (f Factor) IsFederated() bool {
	return f == FactorMicrosoft || f == FactorGoogle || f == FactorGitHub
}

// AALOf は満たした要素から保証レベルを決める。パスキー（UV 必須）と Microsoft の多要素（mfa）は単独で aal2。
// それ以外は「SSO（一つ目）＋認証アプリかリカバリーコード（二つ目）」のときだけ aal2。
// SSO どうしの組み合わせ（Microsoft と Google など）は2つ目の確認にならないので aal1 のまま。
func AALOf(factors []Factor) AAL {
	if slices.Contains(factors, FactorPasskey) || slices.Contains(factors, FactorMFA) {
		return AAL2
	}
	hasSecond := slices.Contains(factors, FactorTOTP) || slices.Contains(factors, FactorRecoveryCode)
	hasFirst := false
	for _, f := range factors {
		hasFirst = hasFirst || f.IsFederated()
	}
	if hasSecond && hasFirst {
		return AAL2
	}
	return AAL1
}

// Status はアカウントの状態（03-FR-01）。
type Status string

const (
	StatusActive    Status = "active"
	StatusSuspended Status = "suspended"
	StatusDormant   Status = "dormant"
	StatusWithdrawn Status = "withdrawn" // 退会（匿名化の後）
)

// Person は認証の主体。
type Person struct {
	ID             [16]byte
	Email          string
	DisplayName    string
	Status         Status
	IsAdmin        bool
	AdminSince     *time.Time
	WebAuthnHandle []byte
}

var (
	ErrLoginFailed     = errors.New("identity: cannot sign in")
	ErrInactive        = errors.New("identity: account is not active")
	ErrLastCredential  = errors.New("identity: cannot remove the last sign-in method")
	ErrNotFound        = errors.New("identity: not found")
	ErrEmailTaken      = errors.New("identity: the email is used by another person")
	ErrWithdrawnPerson = errors.New("identity: the person has withdrawn and cannot be changed")
	ErrRateLimited     = errors.New("identity: too many attempts")
	ErrStepUpRequired  = errors.New("identity: re-authentication required")
	ErrFlagged         = errors.New("identity: this credential needs review")
	// ErrSearchQuery は、人を探す言葉が短すぎるか長すぎるとき
	ErrSearchQuery = errors.New("identity: search query must be 2 to 100 characters")
	ErrSelf        = errors.New("identity: cannot be done on yourself")
	// ErrNotAllowed は操作する権限がないとき
	ErrNotAllowed = errors.New("identity: not allowed")
	// ErrInvalid は入力の検査に通らないとき（メール・名前・年の範囲など）
	ErrInvalid = errors.New("identity: invalid input")
	// ErrMicrosoftFirst は、まだ Microsoft で一度も使っていない人が Google・GitHub で入ろうとしたとき（決定 2026-12-20）
	ErrMicrosoftFirst = fmt.Errorf("%w: the first sign-in must use Microsoft", ErrLoginFailed)
	// ErrLastMicrosoft は、Microsoft の連携を外そうとしたとき（一つしかないので、外すと Microsoft で入れなくなる）
	ErrLastMicrosoft = errors.New("identity: the Microsoft link cannot be removed")
	// ErrLinkConflict は、提供元の本人が既に別の人・別の連携に結び付いているとき（画面に「別のアカウントに結び付いています」）
	// いずれも ErrLoginFailed を包む（呼び出し側は理由を見分けてよいし、見分けなければ「ログインできない」として扱える）
	ErrLinkConflict = fmt.Errorf("%w: the provider account is linked to another person", ErrLoginFailed)
	// ErrEmailUnverified は、Google・GitHub の検証済みのメールがないとき（未検証のメールでは連携しない）
	ErrEmailUnverified = fmt.Errorf("%w: the provider email is not verified", ErrLoginFailed)
	// ErrSignupTicket は登録チケットが使えないとき（署名・期限・宛先・一度使ったもの）
	ErrSignupTicket = errors.New("identity: signup ticket is invalid")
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
