// Package pg は組織図の読み取りと、組織の代表者の保存。旧 Hono の Drizzle の表（users・user_roles・
// departments・department_units・settings）をそのまま使う（02-FR-08）。
package pg

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/org/app"
	"github.com/fumikun/hr/services/system/internal/org/domain"
)

// 代表者だけを持っていた頃のキーのまま使う（値は { userId, deputyIds, directReports }。古い値も読める）
const leadershipKey = "org_representative"

// Store は app.Store の実装。
type Store struct{ R *tx.PgxRunner }

// NewStore は Store を作る。
func NewStore(r *tx.PgxRunner) *Store { return &Store{R: r} }

var _ app.Store = (*Store)(nil)

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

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
	rows, err := s.q(ctx).Query(ctx, `SELECT id, department_id, name FROM department_units ORDER BY department_id, id`)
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

// Persons は全員と、その役職（メールアドレスは読まない）。
func (s *Store) Persons(ctx context.Context) ([]domain.Person, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT u.id, p.id, u.name FROM users u LEFT JOIN person p ON p.legacy_id = u.id ORDER BY u.id`)
	if err != nil {
		return nil, err
	}
	out := []domain.Person{}
	idx := map[int]int{}
	for rows.Next() {
		var p domain.Person
		if err := rows.Scan(&p.ID, &p.PersonID, &p.Name); err != nil {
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
	roles, err := s.q(ctx).Query(ctx, `SELECT user_id, department_id, kind, position, unit_id FROM user_roles ORDER BY user_id, department_id`)
	if err != nil {
		return nil, err
	}
	defer roles.Close()
	for roles.Next() {
		var userID int
		var r domain.Role
		if err := roles.Scan(&userID, &r.DepartmentID, &r.Kind, &r.Position, &r.UnitID); err != nil {
			return nil, err
		}
		if i, ok := idx[userID]; ok {
			out[i].Roles = append(out[i].Roles, r)
		}
	}
	return out, roles.Err()
}

// Leadership は組織の代表者（なければ空）。
func (s *Store) Leadership(ctx context.Context) (domain.Leadership, error) {
	var raw []byte
	err := s.q(ctx).QueryRow(ctx, `SELECT value::text FROM settings WHERE key = $1`, leadershipKey).Scan(&raw)
	out := domain.Leadership{DeputyIDs: []int{}, DirectReports: []domain.DirectReport{}}
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	var v struct {
		UserID        *int  `json:"userId"`
		DeputyIDs     []int `json:"deputyIds"`
		DirectReports []struct {
			UserID int     `json:"userId"`
			Title  *string `json:"title"`
		} `json:"directReports"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return out, err
	}
	out.RepresentativeID = v.UserID
	if v.DeputyIDs != nil {
		out.DeputyIDs = v.DeputyIDs
	}
	for _, r := range v.DirectReports {
		out.DirectReports = append(out.DirectReports, domain.DirectReport{UserID: r.UserID, Title: r.Title})
	}
	return out, nil
}

// SetLeadership は組織の代表者を保存する（旧 Hono と同じ形の値）。
func (s *Store) SetLeadership(ctx context.Context, l domain.Leadership) error {
	type dr struct {
		UserID int     `json:"userId"`
		Title  *string `json:"title"`
	}
	drs := []dr{}
	for _, r := range l.DirectReports {
		drs = append(drs, dr{UserID: r.UserID, Title: r.Title})
	}
	b, err := json.Marshal(map[string]any{"userId": l.RepresentativeID, "deputyIds": l.DeputyIDs, "directReports": drs})
	if err != nil {
		return err
	}
	_, err = s.q(ctx).Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1, $2::jsonb)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, leadershipKey, b)
	return err
}
