// Package domain は執行部・放送部の所属（licensegroup）の規則。DB と HTTP に依存しない。
//
// 所属は、ユーザー画面で付ける（執行部・放送部。役職つき）。高実は部門の所属（今の年度のスタッフ）で決まり、名簿は持たない。
// 一人は、高実・執行部・放送部のどれにも兼務で入れる（2026-12-28 の決定。Buddycom は KOS と連動しない）。
package domain

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

// 組の code（DB の license_group.code と同じ）
const (
	CodeCommittee = "committee" // 高実（実行委員会）
	CodeExecutive = "executive" // 執行部
	CodeBroadcast = "broadcast" // 放送部
)

// MaxTitle は役職の長さの上限（文字）
const MaxTitle = 100

// ErrInvalid は組・役職が規則に合わないとき。
var ErrInvalid = errors.New("licensegroup: invalid input")

// Codes は組の並び（高実・執行部・放送部）
var Codes = []string{CodeCommittee, CodeExecutive, CodeBroadcast}

// RosterCodes は名簿（役職つきの所属）を持つ組。高実は含まない。
var RosterCodes = []string{CodeExecutive, CodeBroadcast}

// ValidRosterCode は名簿を持つ組か。
func ValidRosterCode(c string) bool { return slices.Contains(RosterCodes, c) }

// NormalizeTitle は役職を整える（前後の空白を除く）。空と長すぎるものは ErrInvalid。
func NormalizeTitle(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > MaxTitle {
		return "", ErrInvalid
	}
	return s, nil
}
