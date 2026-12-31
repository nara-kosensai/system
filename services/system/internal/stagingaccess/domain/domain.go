// Package domain はステージング環境に入れる人（SPEC-26）の決まり。
package domain

import (
	"crypto/sha256"
	"errors"
	"net/mail"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// MaxMembers は一つのグループに入れられる人数（KOS の人と外部の人の合計。Cloudflare の Rule group の規則の上限 1,000 より小さくする）。
const MaxMembers = 500

// 外部の人の名前とメールの長さの上限（26-FR-08）
const (
	MaxGuestName  = 100
	MaxGuestEmail = 254
)

// Refresh は、変更がなくても写し直す間隔（Cloudflare の側で書き換えられたものを戻す）。
const Refresh = time.Hour

var (
	// ErrNotFound は、グループか人がない
	ErrNotFound = errors.New("stagingaccess: not found")
	// ErrPersonInactive は、停止・休眠・退会の人を足そうとした
	ErrPersonInactive = errors.New("stagingaccess: the person is not active")
	// ErrFull は、グループの人数の上限
	ErrFull = errors.New("stagingaccess: the group is full")
	// ErrPersonExists は、外部の人として足そうとしたメールが KOS の人にある（停止中の人を入れ直す抜け道を塞ぐ）
	ErrPersonExists = errors.New("stagingaccess: a person with this email is already in KOS")
	// ErrInvalidGuest は、外部の人の名前かメールが決まりに合わない
	ErrInvalidGuest = errors.New("stagingaccess: the guest name or email is invalid")
)

// ValidGuest は外部の人の名前とメールを決まりどおりに直す。名前は前後の空白を除いて1〜100字。
// メールは前後の空白を除いて小文字にし、アドレスだけの形（表示名つき・改行・匿名化の宛先・254字超は不可）。
func ValidGuest(name, email string) (string, string, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxGuestName {
		return "", "", ErrInvalidGuest
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if len(email) > MaxGuestEmail || strings.ContainsAny(email, "\r\n") || strings.HasSuffix(email, "@invalid") {
		return "", "", ErrInvalidGuest
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return "", "", ErrInvalidGuest
	}
	return name, email, nil
}

// 写せなかった理由（画面に出す区分）。詳しい中身はログに出す。
const (
	FailAuth        = "auth"        // API トークンが使えない（期限切れ・権限不足）
	FailNotFound    = "not-found"   // Rule group がない
	FailUnavailable = "unavailable" // 届かない・そのほか
)

// Hash はメールの一覧の SHA-256（並びによらない）。
func Hash(emails []string) []byte {
	s := slices.Clone(emails)
	slices.Sort(s)
	h := sha256.Sum256([]byte(strings.Join(s, "\n")))
	return h[:]
}

// State は最後に写した結果。
type State struct {
	Hash     []byte
	SyncedAt *time.Time
	Error    string // 空なら成功
}

// NeedsSync は、今のメールの一覧を写す必要があるか。
// 一度も写しておらず、人もいないグループには触らない（設定した直後に、Cloudflare にある一覧を消さない）。
func (s State) NeedsSync(emails []string, now time.Time) bool {
	if s.SyncedAt == nil && s.Error == "" && len(emails) == 0 {
		return false
	}
	return s.Error != "" || s.SyncedAt == nil || !slices.Equal(s.Hash, Hash(emails)) || now.Sub(*s.SyncedAt) >= Refresh
}
