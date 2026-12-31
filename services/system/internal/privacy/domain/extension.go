// Package domain は保存期限の延長（SPEC-19 19-FR-62）の規則。
package domain

import (
	"errors"
	"time"
	"unicode/utf8"
)

// 延長の状態
const (
	ExtensionPending  = "pending"
	ExtensionApproved = "approved"
	ExtensionRejected = "rejected"
)

// MaxReasonRunes は延長の理由の長さの上限（文字数）。
const MaxReasonRunes = 200

var (
	ErrInvalidExtension   = errors.New("privacy: invalid retention extension")
	ErrSelfApproval       = errors.New("privacy: the requester cannot approve their own extension")
	ErrExtensionDecided   = errors.New("privacy: the extension is already decided")
	ErrExtensionNotFound  = errors.New("privacy: retention extension not found")
	ErrWithdrawNotAllowed = errors.New("privacy: the person cannot withdraw")
	ErrLastAdmin          = errors.New("privacy: the last active administrator cannot withdraw")
	// ErrRepresentative は、団体の代表者が退会しようとしたとき（先に管理者が代表者を変える。10-FR-53）
	ErrRepresentative = errors.New("privacy: a representative of a participation cannot withdraw")
)

// CheckExtension は申請の中身を確かめる。until は、今の保存期限より後の日付でなければならない（今の期限が空なら今日より後）。
func CheckExtension(reason string, until time.Time, current *time.Time, today time.Time) error {
	n := utf8.RuneCountInString(reason)
	if n < 1 || n > MaxReasonRunes {
		return ErrInvalidExtension
	}
	base := today
	if current != nil {
		base = *current
	}
	if !until.After(base) {
		return ErrInvalidExtension
	}
	return nil
}
