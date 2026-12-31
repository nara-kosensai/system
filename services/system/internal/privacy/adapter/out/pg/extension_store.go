package pg

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/privacy/app"
	"github.com/fumikun/hr/services/system/internal/privacy/domain"
)

// ExtensionStore は app.ExtensionStore の PostgreSQL 実装（19-FR-62）。
type ExtensionStore struct{ R *tx.PgxRunner }

var _ app.ExtensionStore = (*ExtensionStore)(nil)

// NewExtensionStore は ExtensionStore を作る。
func NewExtensionStore(r *tx.PgxRunner) *ExtensionStore { return &ExtensionStore{R: r} }

func (s *ExtensionStore) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

// InTx は、ひとまとまりの処理をトランザクションにする。
func (s *ExtensionStore) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return s.R.Run(ctx, fn)
}

// FiscalYearRetainUntil は年度の今の保存期限を返す。年度がなければ domain.ErrExtensionNotFound。
func (s *ExtensionStore) FiscalYearRetainUntil(ctx context.Context, fiscalYearID uuid.UUID) (*time.Time, error) {
	var t *time.Time
	err := s.q(ctx).QueryRow(ctx, `SELECT retain_until FROM fiscal_year WHERE id = $1`, fiscalYearID).Scan(&t)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrExtensionNotFound
	}
	return t, err
}

// InsertExtension は申請を書く。
func (s *ExtensionStore) InsertExtension(ctx context.Context, e app.Extension) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO retention_extension (id, fiscal_year_id, until_date, reason, status, requested_by, requested_at)
VALUES ($1, $2, $3::date, $4, $5, $6, $7)`, e.ID, e.FiscalYearID, e.Until.Format("2006-01-02"), e.Reason, e.Status, e.RequestedBy, e.RequestedAt)
	return err
}

const extensionCols = `id, fiscal_year_id, until_date, reason, status, requested_by, requested_at, approved_by, decided_at`

func scanExtension(row pgx.Row) (app.Extension, error) {
	var e app.Extension
	err := row.Scan(&e.ID, &e.FiscalYearID, &e.Until, &e.Reason, &e.Status, &e.RequestedBy, &e.RequestedAt, &e.ApprovedBy, &e.DecidedAt)
	return e, err
}

// Extension は申請を一つ返す。なければ domain.ErrExtensionNotFound。
func (s *ExtensionStore) Extension(ctx context.Context, id uuid.UUID) (app.Extension, error) {
	e, err := scanExtension(s.q(ctx).QueryRow(ctx, `SELECT `+extensionCols+` FROM retention_extension WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Extension{}, domain.ErrExtensionNotFound
	}
	return e, err
}

// ListExtensions は申請を新しい順に返す。
func (s *ExtensionStore) ListExtensions(ctx context.Context) ([]app.Extension, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+extensionCols+` FROM retention_extension ORDER BY requested_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.Extension{}
	for rows.Next() {
		e, err := scanExtension(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// DecideExtension は未決定の申請だけを決める。決めたら true。
func (s *ExtensionStore) DecideExtension(ctx context.Context, id uuid.UUID, status string, approver *uuid.UUID, at time.Time) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `UPDATE retention_extension SET status = $2, approved_by = $3, decided_at = $4
WHERE id = $1 AND status = 'pending'`, id, status, approver, at)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// SetRetainUntil は年度の保存期限を変える。
func (s *ExtensionStore) SetRetainUntil(ctx context.Context, fiscalYearID uuid.UUID, until time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE fiscal_year SET retain_until = $2::date WHERE id = $1`, fiscalYearID, until.Format("2006-01-02"))
	return err
}
