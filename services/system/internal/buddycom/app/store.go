// Package app は Buddycom 連携（旧 Hono の buddycom）のユースケース（16-FR-10〜13）。
package app

import (
	"context"
	"time"

	"github.com/fumikun/hr/services/system/internal/buddycom/domain"
)

// StoredAccount はパスワードの暗号文を持つアカウント。PasswordEnc が空なら、パスワードはまだない。
type StoredAccount struct {
	domain.Account
	PasswordEnc []byte
}

// Store は永続化の口。実装は adapter/out/pg（旧 Drizzle の表 buddycom_*・users・user_roles・departments・settings をそのまま使う）。
type Store interface {
	Persons(ctx context.Context) ([]domain.Person, error)
	Departments(ctx context.Context) ([]domain.Department, error)
	Units(ctx context.Context) ([]domain.Unit, error)

	// Accounts は全件（パスワードの暗号文は含まない）
	Accounts(ctx context.Context) ([]domain.Account, error)
	// Account は1件（なければ nil）。暗号文を含む
	Account(ctx context.Context, studentNo string) (*StoredAccount, error)
	// MergeImported は CSV の分を追加・更新する。CSV にない既存アカウントと手動のログインIDは残す
	MergeImported(ctx context.Context, rows []StoredAccount, at time.Time) error
	// SaveAccount は1人分を上書きする（初回表示は消す）
	SaveAccount(ctx context.Context, a StoredAccount, at time.Time) error
	MarkViewed(ctx context.Context, studentNo string, at time.Time) error

	GlobalPeriod(ctx context.Context) (domain.Period, error)
	SetGlobalPeriod(ctx context.Context, p domain.Period) error
	DeptPeriods(ctx context.Context) (map[int]domain.Period, error)
	// DeptPeriod は部門の設定（なければ nil）
	DeptPeriod(ctx context.Context, departmentID int) (*domain.Period, error)
	// SetDeptPeriod は p が空なら行を消す
	SetDeptPeriod(ctx context.Context, departmentID int, p domain.Period) error

	// LegacyPasswords は学籍番号の順に、after より後の暗号文を limit 件返す（再暗号化の用）
	LegacyPasswords(ctx context.Context, after string, limit int) ([]StoredAccount, error)
	// ReplacePassword は暗号文が old のままのときだけ new に差し替える（同時の変更を上書きしない）
	ReplacePassword(ctx context.Context, studentNo string, old, new []byte) (bool, error)
}
