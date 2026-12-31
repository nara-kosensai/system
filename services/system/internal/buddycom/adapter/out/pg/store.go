// Package pg は Buddycom 連携の永続化。旧 Hono の Drizzle の表（buddycom_accounts・
// buddycom_periods・settings・users・user_roles・departments・department_units）をそのまま使う（02-FR-08）。
package pg

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/buddycom/app"
	"github.com/fumikun/hr/services/system/internal/buddycom/domain"
)

const periodKey = "buddycom.period"

// Store は app.Store の実装。
type Store struct{ R *tx.PgxRunner }

// NewStore は Store を作る。
func NewStore(r *tx.PgxRunner) *Store { return &Store{R: r} }

var _ app.Store = (*Store)(nil)

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

// nonNilBytes は NULL を避ける（passwordEnc は NOT NULL。空は「パスワードなし」）。
func nonNilBytes(b []byte) []byte {
	if b == nil {
		return []byte{}
	}
	return b
}

func (s *Store) Persons(ctx context.Context) ([]domain.Person, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, email, name, is_admin FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	out := []domain.Person{}
	idx := map[int]int{}
	for rows.Next() {
		var p domain.Person
		if err := rows.Scan(&p.ID, &p.Email, &p.Name, &p.IsAdmin); err != nil {
			rows.Close()
			return nil, err
		}
		p.Roles = []domain.Role{}
		idx[p.ID] = len(out)
		out = append(out, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rr, err := s.q(ctx).Query(ctx, `SELECT user_id, department_id, kind::text, position, unit_id FROM user_roles ORDER BY user_id, department_id`)
	if err != nil {
		return nil, err
	}
	defer rr.Close()
	for rr.Next() {
		var uid int
		var r domain.Role
		var kind string
		if err := rr.Scan(&uid, &r.DepartmentID, &kind, &r.Position, &r.UnitID); err != nil {
			return nil, err
		}
		r.Manager = kind == "manager"
		if i, ok := idx[uid]; ok {
			out[i].Roles = append(out[i].Roles, r)
		}
	}
	return out, rr.Err()
}

func (s *Store) Departments(ctx context.Context) ([]domain.Department, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, name FROM departments ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Department{}
	for rows.Next() {
		var d domain.Department
		if err := rows.Scan(&d.ID, &d.Name); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) Units(ctx context.Context) ([]domain.Unit, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, department_id, name FROM department_units ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Unit{}
	for rows.Next() {
		var u domain.Unit
		if err := rows.Scan(&u.ID, &u.DepartmentID, &u.Name); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

const accountCols = `student_no, display_name, org_name, role_name, email, login_id, imported_at, first_viewed_at, registered_at`

func scanAccount(row pgx.Row, withPassword bool) (*app.StoredAccount, error) {
	var a app.StoredAccount
	var enc []byte
	dest := []any{&a.StudentNo, &a.DisplayName, &a.OrgName, &a.RoleName, &a.Email, &a.LoginID, &a.ImportedAt, &a.FirstViewedAt, &a.RegisteredAt}
	if withPassword {
		dest = append(dest, &enc)
	}
	if err := row.Scan(dest...); err != nil {
		return nil, err
	}
	a.PasswordEnc = enc
	return &a, nil
}

func (s *Store) Accounts(ctx context.Context) ([]domain.Account, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+accountCols+` FROM buddycom_accounts ORDER BY student_no`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Account{}
	for rows.Next() {
		a, err := scanAccount(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, a.Account)
	}
	return out, rows.Err()
}

func (s *Store) Account(ctx context.Context, studentNo string) (*app.StoredAccount, error) {
	row := s.q(ctx).QueryRow(ctx, `SELECT `+accountCols+`, password_enc FROM buddycom_accounts WHERE student_no = $1`, studentNo)
	a, err := scanAccount(row, true)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return a, err
}

func (s *Store) MergeImported(ctx context.Context, rows []app.StoredAccount, at time.Time) error {
	for _, r := range rows {
		_, err := s.q(ctx).Exec(ctx, `INSERT INTO buddycom_accounts
  (student_no, display_name, org_name, role_name, email, password_enc, imported_at, registered_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $7)
ON CONFLICT (student_no) DO UPDATE SET
  display_name = EXCLUDED.display_name,
  org_name = EXCLUDED.org_name,
  role_name = EXCLUDED.role_name,
  email = EXCLUDED.email,
  password_enc = EXCLUDED.password_enc,
  imported_at = EXCLUDED.imported_at,
  registered_at = COALESCE(buddycom_accounts.registered_at, EXCLUDED.registered_at),
  first_viewed_at = NULL`,
			r.StudentNo, r.DisplayName, r.OrgName, r.RoleName, r.Email, nonNilBytes(r.PasswordEnc), at)
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) SaveAccount(ctx context.Context, a app.StoredAccount, at time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO buddycom_accounts
  (student_no, display_name, org_name, role_name, email, login_id, password_enc, imported_at, registered_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8)
ON CONFLICT (student_no) DO UPDATE SET
  display_name = EXCLUDED.display_name,
  org_name = EXCLUDED.org_name,
  role_name = EXCLUDED.role_name,
  email = EXCLUDED.email,
  login_id = EXCLUDED.login_id,
  password_enc = EXCLUDED.password_enc,
  imported_at = EXCLUDED.imported_at,
  first_viewed_at = NULL`,
		a.StudentNo, a.DisplayName, a.OrgName, a.RoleName, a.Email, a.LoginID, nonNilBytes(a.PasswordEnc), at)
	return err
}

func (s *Store) MarkViewed(ctx context.Context, studentNo string, at time.Time) error {
	// 初回だけ記録する。条件付きの更新なので、同時に開かれても最初の時刻が残る
	_, err := s.q(ctx).Exec(ctx, `UPDATE buddycom_accounts SET first_viewed_at = $2 WHERE student_no = $1 AND first_viewed_at IS NULL`, studentNo, at)
	return err
}

// settingJSON は設定の値を読む。なければ found=false。
func (s *Store) settingJSON(ctx context.Context, key string, v any) (bool, error) {
	var raw []byte
	err := s.q(ctx).QueryRow(ctx, `SELECT value::text FROM settings WHERE key = $1`, key).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(raw, v)
}

func (s *Store) setSettingJSON(ctx context.Context, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.q(ctx).Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1, $2::jsonb)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, key, b)
	return err
}

type periodJSON struct {
	OpensAt  *time.Time `json:"opensAt"`
	ClosesAt *time.Time `json:"closesAt"`
}

func (s *Store) GlobalPeriod(ctx context.Context) (domain.Period, error) {
	var v periodJSON
	if _, err := s.settingJSON(ctx, periodKey, &v); err != nil {
		return domain.Period{}, err
	}
	return domain.Period{OpensAt: v.OpensAt, ClosesAt: v.ClosesAt}, nil
}

func (s *Store) SetGlobalPeriod(ctx context.Context, p domain.Period) error {
	return s.setSettingJSON(ctx, periodKey, periodJSON{OpensAt: p.OpensAt, ClosesAt: p.ClosesAt})
}

func (s *Store) DeptPeriods(ctx context.Context) (map[int]domain.Period, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT department_id, opens_at, closes_at FROM buddycom_periods`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]domain.Period{}
	for rows.Next() {
		var id int
		var p domain.Period
		if err := rows.Scan(&id, &p.OpensAt, &p.ClosesAt); err != nil {
			return nil, err
		}
		out[id] = p
	}
	return out, rows.Err()
}

func (s *Store) DeptPeriod(ctx context.Context, departmentID int) (*domain.Period, error) {
	var p domain.Period
	err := s.q(ctx).QueryRow(ctx, `SELECT opens_at, closes_at FROM buddycom_periods WHERE department_id = $1`, departmentID).Scan(&p.OpensAt, &p.ClosesAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Store) SetDeptPeriod(ctx context.Context, departmentID int, p domain.Period) error {
	if !p.Has() {
		_, err := s.q(ctx).Exec(ctx, `DELETE FROM buddycom_periods WHERE department_id = $1`, departmentID)
		return err
	}
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO buddycom_periods (department_id, opens_at, closes_at) VALUES ($1, $2, $3)
ON CONFLICT (department_id) DO UPDATE SET opens_at = EXCLUDED.opens_at, closes_at = EXCLUDED.closes_at`,
		departmentID, p.OpensAt, p.ClosesAt)
	return err
}

func (s *Store) LegacyPasswords(ctx context.Context, after string, limit int) ([]app.StoredAccount, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT student_no, password_enc FROM buddycom_accounts
WHERE student_no > $1 ORDER BY student_no LIMIT $2`, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.StoredAccount
	for rows.Next() {
		var a app.StoredAccount
		if err := rows.Scan(&a.StudentNo, &a.PasswordEnc); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) ReplacePassword(ctx context.Context, studentNo string, old, newEnc []byte) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `UPDATE buddycom_accounts SET password_enc = $3 WHERE student_no = $1 AND password_enc = $2`,
		studentNo, nonNilBytes(old), nonNilBytes(newEnc))
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}
