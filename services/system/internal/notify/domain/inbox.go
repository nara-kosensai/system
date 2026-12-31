// Package domain は受信箱の規則（SPEC-12）。
package domain

import (
	"errors"
)

var (
	// ErrInvalidItem は、受信箱の項目の内容が正しくないとき（12-FR-03）。
	ErrInvalidItem = errors.New("notify: invalid inbox item")
	// ErrNotFound は、項目がないとき（または、その人のものでないとき）。
	ErrNotFound = errors.New("notify: not found")
	// ErrInvalidSubscription は、Web Push の購読の内容が正しくないとき。
	ErrInvalidSubscription = errors.New("notify: invalid push subscription")
)

// 項目の種類。
const (
	KindTodo   = "todo"   // やること（完了で閉じる）
	KindNotice = "notice" // お知らせ
)

// CheckItem は項目の内容を確かめる。題名は必須。本文は短く（500 字まで）。
func CheckItem(kind, title, body string, priority int) error {
	if kind != KindTodo && kind != KindNotice {
		return ErrInvalidItem
	}
	if title == "" || len([]rune(title)) > 200 {
		return ErrInvalidItem
	}
	if len([]rune(body)) > 500 {
		return ErrInvalidItem
	}
	if priority != 0 && priority != 1 {
		return ErrInvalidItem
	}
	return nil
}
