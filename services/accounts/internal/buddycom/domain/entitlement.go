// Package domain は Buddycom の利用の許可の写し（Kosensai ID 側）の規則（KOSENSAI_ID_PLAN.md §4・SPEC-08 08-FR-20・26）。
// 標準ライブラリと uuid だけを使う。正は KOS（system）で、ここは KOS が送ってきた写しを時刻で判定するだけ。
package domain

import (
	"errors"
	"strings"
	"time"
)

// 割り当ての種類（08-FR-30〜32）
const (
	KindPersonal = "personal" // 学籍番号の人の ID
	KindTeacher  = "teacher"  // 教員の ID
	KindShared   = "shared"   // 共用の ID（管理部門がある）
)

// ErrInvalid は写しの中身が規則に反するとき。
var ErrInvalid = errors.New("buddycom: invalid entitlement")

// ErrIDConflict は、別の人の割り当てと同じ id を送ったとき（割り当ては人から人へ移さない）。
var ErrIDConflict = errors.New("buddycom: entitlement id belongs to another person")

// Entitlement は、ある人が使ってよい Buddycom の ID（KOS の割り当て 1 件の写し）。
type Entitlement struct {
	ID       string // KOS の割り当て（buddycom_grant）の id（UUID の文字列）
	PersonID string // 人の id（account.id の UUID の文字列）
	LoginID  string // '@' より前
	Kind     string
	// DisplayName は画面と属性に出す名前。DepartmentName は共用の ID の管理部門（なければ空）
	DisplayName    string
	DepartmentName string
	// Title は役職（SAML の title 属性。空なら出さない）。執行部・放送部の役職など（08-FR-4-2）
	Title      string
	ValidFrom  time.Time
	ValidUntil *time.Time // nil は無期限
	// Approved は KOS の承認（08-FR-26）。Revoked は KOS の取り消し。どちらも使える条件
	Approved bool
	Revoked  bool
	// DistributionFrom / Until は配布期間（KOS が決めた、この割り当ての窓）。nil はその側に制限なし
	DistributionFrom  *time.Time
	DistributionUntil *time.Time
}

// Validate は写しの中身を確かめる（KOS から来た値を信じすぎないため）。
func (e Entitlement) Validate() error {
	if e.ID == "" || e.PersonID == "" {
		return ErrInvalid
	}
	if e.LoginID == "" || strings.ContainsAny(e.LoginID, "@ \t\r\n") || len(e.LoginID) > 254 {
		return ErrInvalid
	}
	switch e.Kind {
	case KindPersonal, KindTeacher, KindShared:
	default:
		return ErrInvalid
	}
	if len(e.DisplayName) > 200 || len(e.DepartmentName) > 200 || len(e.Title) > 200 {
		return ErrInvalid
	}
	if e.ValidFrom.IsZero() {
		return ErrInvalid
	}
	if e.ValidUntil != nil && !e.ValidUntil.After(e.ValidFrom) {
		return ErrInvalid
	}
	if e.DistributionFrom != nil && e.DistributionUntil != nil && !e.DistributionUntil.After(*e.DistributionFrom) {
		return ErrInvalid
	}
	return nil
}

// InValidity は、今の時刻が有効期間の中か（開始を含み、終了を含まない）。
func (e Entitlement) InValidity(now time.Time) bool {
	return !now.Before(e.ValidFrom) && (e.ValidUntil == nil || now.Before(*e.ValidUntil))
}

// Active は承認されていて、取り消されておらず、有効期間の中か（08-FR-26）。
func (e Entitlement) Active(now time.Time) bool {
	return e.Approved && !e.Revoked && e.InValidity(now)
}

// WindowOpen は配布期間の中か（08-FR-20）。
func (e Entitlement) WindowOpen(now time.Time) bool {
	return (e.DistributionFrom == nil || !now.Before(*e.DistributionFrom)) &&
		(e.DistributionUntil == nil || now.Before(*e.DistributionUntil))
}

// IsShared は共用の ID か。
func IsShared(kind string) bool { return kind == KindShared }
