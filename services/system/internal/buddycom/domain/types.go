package domain

import "time"

// Role は人の部門の所属（旧 user_roles）。
type Role struct {
	DepartmentID int
	Manager      bool // kind = manager（幹部）
	Position     *string
	UnitID       *int
}

// Person は人（旧 users と所属）。IsAdmin は管理者。
type Person struct {
	ID      int
	Email   string
	Name    string
	IsAdmin bool
	Roles   []Role
}

// IsManager は幹部の所属があるか。
func (p Person) IsManager() bool {
	for _, r := range p.Roles {
		if r.Manager {
			return true
		}
	}
	return false
}

// Department は部門。
type Department struct {
	ID   int
	Name string
}

// Unit は部門の中の課・班。
type Unit struct {
	ID           int
	DepartmentID int
	Name         string
}

// Account は Buddycom のアカウント（パスワードを含まない）。PasswordEnc は保存の時だけ使う。
type Account struct {
	StudentNo   string
	DisplayName string
	OrgName     *string
	RoleName    *string
	Email       *string
	LoginID     *string
	ImportedAt  time.Time
	// FirstViewedAt は本人が初めて表示した時刻。nil は未表示
	FirstViewedAt *time.Time
	// RegisteredAt は Buddycom に作成済みになった時刻。nil は、このシステムが作ったパスワードをまだ取り込んでいない
	RegisteredAt *time.Time
}
