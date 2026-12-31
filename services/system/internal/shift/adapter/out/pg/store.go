// Package pg は希望（シフト）の永続化。旧 Hono の Drizzle の表（users・user_roles・availabilities・
// departments・posts・post_members・post_departments・shift_slots・scope_settings・settings）を、そのまま読み書きする（02-FR-08）。
package pg

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/shift/app"
	"github.com/fumikun/hr/services/system/internal/shift/domain"
)

const (
	periodKey    = "availability_period"
	eventDaysKey = "event_days"
)

// Store は app.Store の実装。
type Store struct{ R *tx.PgxRunner }

// NewStore は Store を作る。
func NewStore(r *tx.PgxRunner) *Store { return &Store{R: r} }

var _ app.Store = (*Store)(nil)

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

// settingValue は settings の値を読む。なければ found が false。
func (s *Store) settingValue(ctx context.Context, key string) (raw []byte, found bool, err error) {
	err = s.q(ctx).QueryRow(ctx, `SELECT value::text FROM settings WHERE key = $1`, key).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	return raw, err == nil, err
}

func (s *Store) setSetting(ctx context.Context, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.q(ctx).Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1, $2::jsonb)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, key, b)
	return err
}

func (s *Store) Period(ctx context.Context) (domain.Period, error) {
	raw, found, err := s.settingValue(ctx, periodKey)
	if err != nil || !found {
		return domain.Period{}, err
	}
	var v struct {
		OpensAt  *time.Time `json:"opensAt"`
		ClosesAt *time.Time `json:"closesAt"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return domain.Period{}, err
	}
	return domain.Period{OpensAt: v.OpensAt, ClosesAt: v.ClosesAt}, nil
}

func (s *Store) SetPeriod(ctx context.Context, p domain.Period) error {
	return s.setSetting(ctx, periodKey, map[string]any{"opensAt": p.OpensAt, "closesAt": p.ClosesAt})
}

func (s *Store) EventDays(ctx context.Context) ([]string, bool, error) {
	raw, found, err := s.settingValue(ctx, eventDaysKey)
	if err != nil || !found {
		return nil, false, err
	}
	var days []string
	if err := json.Unmarshal(raw, &days); err != nil {
		return nil, false, err
	}
	if days == nil {
		days = []string{}
	}
	return days, true, nil
}

func (s *Store) SetEventDays(ctx context.Context, days []string) error {
	return s.setSetting(ctx, eventDaysKey, days)
}

func (s *Store) Scopes(ctx context.Context) ([]domain.ScopeSetting, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT scope_type, scope_id, opens_at, closes_at, days FROM scope_settings ORDER BY scope_type, scope_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.ScopeSetting{}
	for rows.Next() {
		var x domain.ScopeSetting
		var typ string
		var days []string
		if err := rows.Scan(&typ, &x.ID, &x.OpensAt, &x.ClosesAt, &days); err != nil {
			return nil, err
		}
		x.Type = domain.ScopeType(typ)
		// NULL（引き継ぐ）は nil、空の配列は空のまま
		if days != nil {
			x.Days = days
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Store) SetScope(ctx context.Context, x domain.ScopeSetting) error {
	if x.OpensAt == nil && x.ClosesAt == nil && x.Days == nil {
		_, err := s.q(ctx).Exec(ctx, `DELETE FROM scope_settings WHERE scope_type = $1 AND scope_id = $2`, string(x.Type), x.ID)
		return err
	}
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO scope_settings (scope_type, scope_id, opens_at, closes_at, days)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (scope_type, scope_id) DO UPDATE SET opens_at = EXCLUDED.opens_at, closes_at = EXCLUDED.closes_at, days = EXCLUDED.days`,
		string(x.Type), x.ID, x.OpensAt, x.ClosesAt, x.Days)
	return err
}

func (s *Store) Departments(ctx context.Context) ([]app.Department, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, name, activated_at FROM departments ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.Department{}
	for rows.Next() {
		var d app.Department
		if err := rows.Scan(&d.ID, &d.Name, &d.ActivatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Posts は持ち場（旧 loadPosts と同じ並び・同じ中身）。
func (s *Store) Posts(ctx context.Context) ([]domain.PostScope, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, department_id, restricted FROM posts ORDER BY department_id, id`)
	if err != nil {
		return nil, err
	}
	out := []domain.PostScope{}
	for rows.Next() {
		var p domain.PostScope
		if err := rows.Scan(&p.ID, &p.DepartmentID, &p.Restricted); err != nil {
			rows.Close()
			return nil, err
		}
		p.MemberIDs, p.SharedDepartmentIDs = []int{}, []int{}
		out = append(out, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	idx := map[int]int{}
	for i, p := range out {
		idx[p.ID] = i
	}
	members, err := s.q(ctx).Query(ctx, `SELECT post_id, user_id FROM post_members ORDER BY post_id, user_id`)
	if err != nil {
		return nil, err
	}
	defer members.Close()
	for members.Next() {
		var postID, userID int
		if err := members.Scan(&postID, &userID); err != nil {
			return nil, err
		}
		if i, ok := idx[postID]; ok {
			out[i].MemberIDs = append(out[i].MemberIDs, userID)
		}
	}
	if err := members.Err(); err != nil {
		return nil, err
	}
	shared, err := s.q(ctx).Query(ctx, `SELECT post_id, department_id FROM post_departments ORDER BY post_id, department_id`)
	if err != nil {
		return nil, err
	}
	defer shared.Close()
	for shared.Next() {
		var postID, deptID int
		if err := shared.Scan(&postID, &deptID); err != nil {
			return nil, err
		}
		if i, ok := idx[postID]; ok {
			out[i].SharedDepartmentIDs = append(out[i].SharedDepartmentIDs, deptID)
		}
	}
	return out, shared.Err()
}

func (s *Store) Slots(ctx context.Context) ([]app.Slot, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, department_id, post_id, starts_at, ends_at FROM shift_slots ORDER BY starts_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.Slot{}
	for rows.Next() {
		var sl app.Slot
		if err := rows.Scan(&sl.ID, &sl.DepartmentID, &sl.PostID, &sl.StartsAt, &sl.EndsAt); err != nil {
			return nil, err
		}
		out = append(out, sl)
	}
	return out, rows.Err()
}

func (s *Store) Roles(ctx context.Context, userID int) ([]app.Role, bool, error) {
	var one int
	err := s.q(ctx).QueryRow(ctx, `SELECT 1 FROM users WHERE id = $1`, userID).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	rows, err := s.q(ctx).Query(ctx, `SELECT department_id, requires_availability FROM user_roles WHERE user_id = $1 ORDER BY department_id`, userID)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := []app.Role{}
	for rows.Next() {
		var r app.Role
		if err := rows.Scan(&r.DepartmentID, &r.RequiresAvailability); err != nil {
			return nil, false, err
		}
		out = append(out, r)
	}
	return out, true, rows.Err()
}

func (s *Store) Availability(ctx context.Context, userID int) (*time.Time, []domain.Entry, error) {
	var submitted *time.Time
	err := s.q(ctx).QueryRow(ctx, `SELECT availability_submitted_at FROM users WHERE id = $1`, userID).Scan(&submitted)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, err
	}
	rows, err := s.q(ctx).Query(ctx, `SELECT type, department_id, starts_at, ends_at FROM availabilities
WHERE user_id = $1 ORDER BY starts_at, id`, userID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := []domain.Entry{}
	for rows.Next() {
		var e domain.Entry
		var typ string
		if err := rows.Scan(&typ, &e.DepartmentID, &e.StartsAt, &e.EndsAt); err != nil {
			return nil, nil, err
		}
		e.Type = domain.Type(typ)
		out = append(out, e)
	}
	return submitted, out, rows.Err()
}

func (s *Store) ReplaceAvailability(ctx context.Context, userID int, entries []domain.Entry, at time.Time) error {
	q := s.q(ctx)
	if _, err := q.Exec(ctx, `DELETE FROM availabilities WHERE user_id = $1`, userID); err != nil {
		return err
	}
	for _, e := range entries {
		if _, err := q.Exec(ctx, `INSERT INTO availabilities (user_id, department_id, starts_at, ends_at, type)
VALUES ($1, $2, $3, $4, $5)`, userID, e.DepartmentID, e.StartsAt, e.EndsAt, string(e.Type)); err != nil {
			return err
		}
	}
	_, err := q.Exec(ctx, `UPDATE users SET availability_submitted_at = $2 WHERE id = $1`, userID, at)
	return err
}

func (s *Store) InputStatus(ctx context.Context) ([]app.InputStatus, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT u.id, u.name, u.email, u.availability_submitted_at,
  EXISTS (SELECT 1 FROM user_roles r WHERE r.user_id = u.id AND r.requires_availability),
  (SELECT count(*) FROM availabilities a WHERE a.user_id = u.id)
FROM users u ORDER BY u.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.InputStatus{}
	for rows.Next() {
		var x app.InputStatus
		var n int64
		if err := rows.Scan(&x.UserID, &x.Name, &x.Email, &x.SubmittedAt, &x.Required, &n); err != nil {
			return nil, err
		}
		x.EntryCount = int(n)
		out = append(out, x)
	}
	return out, rows.Err()
}
