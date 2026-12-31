// Package domain は招待コード（属性ごとの招待）の規則。DB と HTTP に依存しない。
//
// 招待コードは管理者と、自分の団体の分だけ代表者が作る。コードを入力して Microsoft（学校のアカウント）で登録した人は、コードの属性（所属と、参加の役割）で
// KOS の人になる。照合は SHA-256 で行い、発行した人があとで見るための控えは暗号化して持つ。期限は必ずある。
// 表と型の名前（invite_link・Link）は、招待URL だったころのまま使っている（00107 でコードに替えた）。
package domain

import (
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// 期限と上限（決め事）。期限は必ず決める。既定は14日、最長は90日。
const (
	DefaultTTL = 14 * 24 * time.Hour
	MaxTTL     = 90 * 24 * time.Hour
	// MaxLabel は管理用の名前の長さの上限（文字）
	MaxLabel = 100
	// MaxUses は使用の上限の最大（これを超える上限は付けない。大量の登録は、人ごとの招待ではなく別の経路で行う）
	MaxUses = 10000
)

// 状態（表示と、使えるかの判定に使う）
const (
	StatusActive    = "active"
	StatusExpired   = "expired"
	StatusRevoked   = "revoked"
	StatusExhausted = "exhausted"
)

var (
	// ErrInvalid は作るときの入力が規則に合わないとき。
	ErrInvalid = errors.New("invite: invalid link")
	// ErrUnusable は、リンクが使えないとき（期限切れ・取り消し・上限まで使い切り・無い）。
	ErrUnusable = errors.New("invite: link is not usable")
	// ErrNotAllowed は、その参加のリンクを作る・見る・取り消す権限がないとき。
	ErrNotAllowed = errors.New("invite: not allowed")
	// ErrNotFound は、無いリンクを指したとき（管理者の操作）。
	ErrNotFound = errors.New("invite: not found")
	// ErrEmailTaken は、登録のメールが、既に別の人（別の id）の KOS にあるとき。登録は作らない。
	ErrEmailTaken = errors.New("invite: email is already used by another person")
)

// ValidAffiliation は所属の区分として正しいか（人の所属と同じ。student・teacher・external）。
func ValidAffiliation(a string) bool {
	return slices.Contains([]string{"student", "teacher", "external"}, a)
}

// roles は参加の役割（directory の役割と同じ。directory/domain と揃える。app のテストで照合する）。
var roles = []string{"representative", "cook", "seller", "ingredient_manager", "performer", "member"}

// ValidRole は参加の役割として正しいか（directory と同じ）。
func ValidRole(r string) bool { return slices.Contains(roles, r) }

// NewLink は作るリンクの入力。
type NewLink struct {
	Label           string
	Affiliation     string
	ParticipationID *string // 参加の所属（任意。Role と一緒に付く。UUID の文字列）
	Role            string
	// LicenseGroup は組の属性（executive・broadcast。2026-12-22 の決定・10-FR-56）。役職と一緒に付く（年度はない）
	LicenseGroup string
	LicenseTitle string
	ExpiresAt    time.Time
	MaxUses      *int
}

// LicenseGroups は組の属性として使える組（名簿を持つもの。高実は含まない。licensegroup/domain と揃える）
var LicenseGroups = []string{"executive", "broadcast"}

// ValidLicenseGroup は組の属性として正しいか。
func ValidLicenseGroup(g string) bool { return slices.Contains(LicenseGroups, g) }

// Validate は入力が規則に合うかを、今の時刻 now で確かめる。
// 期限は、今より後で、今から MaxTTL 以内。上限は 1 以上 MaxUses 以下。参加と役割は両方か、どちらもなし。
func (n NewLink) Validate(now time.Time) error {
	if !ValidAffiliation(n.Affiliation) {
		return ErrInvalid
	}
	if len([]rune(n.Label)) > MaxLabel {
		return ErrInvalid
	}
	if (n.ParticipationID == nil) != (n.Role == "") {
		return ErrInvalid // 参加と役割は両方、またはどちらもなし
	}
	if n.Role != "" && !ValidRole(n.Role) {
		return ErrInvalid
	}
	// 組の属性: 組と役職は二つで一組。参加とは両立しない（別々のリンクにする）
	if n.LicenseGroup == "" {
		if n.LicenseTitle != "" {
			return ErrInvalid
		}
	} else {
		title := strings.TrimSpace(n.LicenseTitle)
		if !ValidLicenseGroup(n.LicenseGroup) || n.ParticipationID != nil ||
			title == "" || utf8.RuneCountInString(title) > MaxLabel {
			return ErrInvalid
		}
	}
	if !n.ExpiresAt.After(now) || n.ExpiresAt.After(now.Add(MaxTTL)) {
		return ErrInvalid
	}
	if n.MaxUses != nil && (*n.MaxUses < 1 || *n.MaxUses > MaxUses) {
		return ErrInvalid
	}
	return nil
}

// Life は、リンクが使えるかを決める値（期限・取り消し・上限・使った数）。状態の規則はここで決める。
type Life struct {
	ExpiresAt time.Time
	RevokedAt *time.Time
	MaxUses   *int
	Uses      int
}

// Status は今の状態（取り消し・期限・上限の順に見る）。
func (l Life) Status(now time.Time) string {
	switch {
	case l.RevokedAt != nil:
		return StatusRevoked
	case !now.Before(l.ExpiresAt):
		return StatusExpired
	case l.MaxUses != nil && l.Uses >= *l.MaxUses:
		return StatusExhausted
	}
	return StatusActive
}

// Usable は、今このリンクで登録できるか。
func (l Life) Usable(now time.Time) bool { return l.Status(now) == StatusActive }

// CodeLength は招待コードの長さ。ログインの前に誰でも試せて、代表者などの役割も付くので、参加コード（6文字）より長くする。
const CodeLength = 8
