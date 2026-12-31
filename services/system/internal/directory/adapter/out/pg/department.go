package pg

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fumikun/hr/services/system/internal/directory/app"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

func (s *Store) InsertDepartment(ctx context.Context, d app.Department) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO department (id, parent_id, name, sort) VALUES ($1, $2, $3, $4)`, d.ID, d.Parent, d.Name, d.Sort)
	return err
}

func (s *Store) Department(ctx context.Context, id uuid.UUID) (*app.Department, error) {
	var d app.Department
	err := s.q(ctx).QueryRow(ctx, `SELECT id, parent_id, name, sort FROM department WHERE id = $1`, id).
		Scan(&d.ID, &d.Parent, &d.Name, &d.Sort)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func (s *Store) Departments(ctx context.Context, fiscalYearID uuid.UUID) ([]app.Department, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT d.id, d.parent_id, d.name, d.sort, COALESCE(e.active, false)
FROM department d LEFT JOIN department_edition e ON e.department_id = d.id AND e.fiscal_year_id = $1
ORDER BY d.sort, d.name`, fiscalYearID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.Department
	for rows.Next() {
		var d app.Department
		if err := rows.Scan(&d.ID, &d.Parent, &d.Name, &d.Sort, &d.Active); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) SetDepartmentEdition(ctx context.Context, departmentID, fiscalYearID uuid.UUID, active bool) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO department_edition (department_id, fiscal_year_id, active) VALUES ($1, $2, $3)
ON CONFLICT (department_id, fiscal_year_id) DO UPDATE SET active = EXCLUDED.active`, departmentID, fiscalYearID, active)
	return err
}

func (s *Store) IsDepartmentActive(ctx context.Context, departmentID, fiscalYearID uuid.UUID) (bool, error) {
	var active bool
	err := s.q(ctx).QueryRow(ctx, `SELECT active FROM department_edition WHERE department_id = $1 AND fiscal_year_id = $2`,
		departmentID, fiscalYearID).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return active, err
}

func (s *Store) InsertStaff(ctx context.Context, st app.StaffAssignment) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position, created_at)
VALUES ($1, $2, $3, $4, $5, $6)`, st.ID, st.PersonID, st.FiscalYearID, st.DepartmentID, string(st.Position), st.CreatedAt)
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return app.ErrDuplicateStaff
	}
	if errors.As(err, &pe) && pe.Code == "23503" {
		return domain.ErrNotFound
	}
	return err
}

// DeleteStaff はスタッフの所属を消し、その人の ID を返す（なければ ok=false）。
func (s *Store) DeleteStaff(ctx context.Context, id uuid.UUID) (uuid.UUID, bool, error) {
	var person uuid.UUID
	err := s.q(ctx).QueryRow(ctx, `DELETE FROM staff_assignment WHERE id = $1 RETURNING person_id`, id).Scan(&person)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	return person, true, nil
}

func (s *Store) StaffOf(ctx context.Context, fiscalYearID uuid.UUID, departmentID *uuid.UUID) ([]app.StaffAssignment, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, person_id, fiscal_year_id, department_id, position, created_at
FROM staff_assignment WHERE fiscal_year_id = $1 AND ($2::uuid IS NULL OR department_id = $2)
ORDER BY created_at, id`, fiscalYearID, departmentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.StaffAssignment
	for rows.Next() {
		var st app.StaffAssignment
		var pos string
		if err := rows.Scan(&st.ID, &st.PersonID, &st.FiscalYearID, &st.DepartmentID, &pos, &st.CreatedAt); err != nil {
			return nil, err
		}
		st.Position = domain.Position(pos)
		out = append(out, st)
	}
	return out, rows.Err()
}

func (s *Store) StaffForRollover(ctx context.Context, from, to uuid.UUID) ([]app.RolloverRow, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT sa.person_id, sa.department_id, sa.position, p.affiliation,
  COALESCE(ft.grade, 0), COALESCE(tt.grade, 0), COALESCE(de.active, false)
FROM staff_assignment sa
JOIN person p ON p.id = sa.person_id
LEFT JOIN person_term ft ON ft.person_id = sa.person_id AND ft.fiscal_year_id = $1
LEFT JOIN person_term tt ON tt.person_id = sa.person_id AND tt.fiscal_year_id = $2
LEFT JOIN department_edition de ON de.department_id = sa.department_id AND de.fiscal_year_id = $2
WHERE sa.fiscal_year_id = $1
ORDER BY sa.created_at, sa.id`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.RolloverRow
	for rows.Next() {
		var r app.RolloverRow
		var pos string
		if err := rows.Scan(&r.PersonID, &r.DepartmentID, &pos, &r.Affiliation, &r.FromGrade, &r.ToGrade, &r.DeptActive); err != nil {
			return nil, err
		}
		r.Position = domain.Position(pos)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) CopyStaffIfAbsent(ctx context.Context, st app.StaffAssignment) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position, created_at)
VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (person_id, fiscal_year_id, department_id) DO NOTHING`,
		st.ID, st.PersonID, st.FiscalYearID, st.DepartmentID, string(st.Position), st.CreatedAt)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}
