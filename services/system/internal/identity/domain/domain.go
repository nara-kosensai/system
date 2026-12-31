// Package domain は ID 基盤の規則（SPEC-03）を持つ。標準ライブラリと、セッションの決まり（libs/go/rp/session）だけに依存する。
package domain

import (
	"errors"

	"github.com/fumikun/hr/libs/go/rp/session"
)

// セッション・要素・人の決まりは、POS（services/pos）と共通の libs/go/rp/session が持つ。ここは KOS の中での名前。
type (
	Factor      = session.Factor
	AAL         = session.AAL
	Status      = session.Status
	Affiliation = session.Affiliation
	Person      = session.Person
	Session     = session.Session
	StepUp      = session.StepUp
	OIDCLogin   = session.OIDCLogin
)

const (
	FactorPasskey = session.FactorPasskey
	FactorTOTP    = session.FactorTOTP
	FactorDev     = session.FactorDev

	AAL1 = session.AAL1
	AAL2 = session.AAL2

	FederationMicrosoft = session.FederationMicrosoft

	StatusInvited   = session.StatusInvited
	StatusActive    = session.StatusActive
	StatusSuspended = session.StatusSuspended
	StatusDormant   = session.StatusDormant
	StatusWithdrawn = session.StatusWithdrawn

	AffiliationStudent  = session.AffiliationStudent
	AffiliationTeacher  = session.AffiliationTeacher
	AffiliationExternal = session.AffiliationExternal

	SessionIdle          = session.SessionIdle
	SessionMaxAge        = session.SessionMaxAge
	SessionTouchInterval = session.SessionTouchInterval
	PreSessionTTL        = session.PreSessionTTL

	RealmHR  = session.RealmHR
	RealmPOS = session.RealmPOS

	AnonymisedEmailPrefix = session.AnonymisedEmailPrefix
	AnonymisedEmailSuffix = session.AnonymisedEmailSuffix
)

// NewSession は要素 f でログインしたセッションを作る。
var NewSession = session.NewSession

var (
	ErrLoginFailed    = session.ErrLoginFailed
	ErrInactive       = session.ErrInactive
	ErrNotFound       = session.ErrNotFound
	ErrLastCredential = errors.New("identity: cannot remove the last sign-in method")
	// ErrDormancyByAccounts は、年度末の休眠を KOS で行おうとしたとき（休眠は Kosensai ID が、KOS の一覧で行う。03-FR-72）
	ErrDormancyByAccounts = errors.New("identity: dormancy is run by Kosensai ID from the list KOS sends")
	ErrRateLimited        = errors.New("identity: too many attempts")
	ErrStepUpRequired     = errors.New("identity: re-authentication required")
	ErrFlagged            = errors.New("identity: this credential needs review")
	ErrSelf               = errors.New("identity: cannot be done on yourself")
	// ErrPersonInactive は、停止・休眠・退会などで使えない人への代理操作（SPEC-09）
	ErrPersonInactive = errors.New("identity: the person is not active")
	// ErrActingAlready は、代理操作の中からさらに代理操作を始めたとき
	ErrActingAlready = errors.New("identity: already acting as another person")
)
