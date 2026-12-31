package pg

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// fiscalYearCols は年度を読むときの列（scanFiscalYear と順を揃える）
const fiscalYearCols = `id, number, name, days, prep_from, status, is_current, application_deadline, created_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanFiscalYear(r rowScanner) (domain.FiscalYear, error) {
	var fy domain.FiscalYear
	var status string
	var fyID uuid.UUID
	err := r.Scan(&fyID, &fy.Number, &fy.Name, &fy.Days, &fy.PrepFrom, &status, &fy.IsCurrent, &fy.ApplicationDeadline, &fy.CreatedAt)
	fy.ID = [16]byte(fyID)
	fy.Status = domain.FiscalYearStatus(status)
	return fy, err
}

// CreateFiscalYear は年度を作る。同じ西暦があれば domain.ErrFiscalYearExists。
func (s *Store) CreateFiscalYear(ctx context.Context, fy domain.FiscalYear) error {
	days := fy.Days
	if days == nil {
		// NOT NULL の列なので、空でも空の配列を入れる
		days = []time.Time{}
	}
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO fiscal_year (id, number, name, days, prep_from, status, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)`, uuid.UUID(fy.ID), fy.Number, fy.Name, days, fy.PrepFrom, string(fy.Status), fy.CreatedAt)
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return domain.ErrFiscalYearExists
	}
	return err
}

// FiscalYear は年度を一件読む。なければ domain.ErrNotFound。
func (s *Store) FiscalYear(ctx context.Context, id uuid.UUID) (*domain.FiscalYear, error) {
	fy, err := scanFiscalYear(s.q(ctx).QueryRow(ctx, `SELECT `+fiscalYearCols+` FROM fiscal_year WHERE id = $1`, id))
	if err != nil {
		return nil, notFound(err)
	}
	return &fy, nil
}

// ListFiscalYears は年度の一覧（新しい順）。
func (s *Store) ListFiscalYears(ctx context.Context) ([]domain.FiscalYear, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+fiscalYearCols+` FROM fiscal_year ORDER BY number DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.FiscalYear
	for rows.Next() {
		fy, err := scanFiscalYear(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, fy)
	}
	return out, rows.Err()
}

// UpdateFiscalYear は名前・会期・準備期間・状態を書く。なければ domain.ErrNotFound。
func (s *Store) UpdateFiscalYear(ctx context.Context, fy domain.FiscalYear) error {
	days := fy.Days
	if days == nil {
		days = []time.Time{}
	}
	tag, err := s.q(ctx).Exec(ctx, `UPDATE fiscal_year SET name = $2, days = $3, prep_from = $4, status = $5 WHERE id = $1`,
		uuid.UUID(fy.ID), fy.Name, days, fy.PrepFrom, string(fy.Status))
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrNotFound
	}
	return nil
}

// SetCurrentFiscalYear は今の年度を id の年度だけにする（一つの取引の中で行う）。なければ domain.ErrNotFound。
func (s *Store) SetCurrentFiscalYear(ctx context.Context, id uuid.UUID) error {
	return s.InTx(ctx, func(ctx context.Context) error {
		// 一つずつ入れ替える。先に true にすると、部分一意の制約に当たる
		if _, err := s.q(ctx).Exec(ctx, `UPDATE fiscal_year SET is_current = false WHERE is_current`); err != nil {
			return err
		}
		tag, err := s.q(ctx).Exec(ctx, `UPDATE fiscal_year SET is_current = true WHERE id = $1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return domain.ErrNotFound
		}
		return nil
	})
}
