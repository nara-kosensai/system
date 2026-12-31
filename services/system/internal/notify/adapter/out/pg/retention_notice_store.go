package pg

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/notify/app"
)

// RetentionNoticeStore は app.RetentionNoticeStore の PostgreSQL 実装（19-FR-62）。
type RetentionNoticeStore struct{ R *tx.PgxRunner }

var _ app.RetentionNoticeStore = (*RetentionNoticeStore)(nil)

// NewRetentionNoticeStore は RetentionNoticeStore を作る。
func NewRetentionNoticeStore(r *tx.PgxRunner) *RetentionNoticeStore {
	return &RetentionNoticeStore{R: r}
}

func (s *RetentionNoticeStore) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

// InTx は、ひとまとまりの処理をトランザクションにする。
func (s *RetentionNoticeStore) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return s.R.Run(ctx, fn)
}

// YearsRetainingOn は保存期限が day の年度を返す（day は日付だけを使う）。
func (s *RetentionNoticeStore) YearsRetainingOn(ctx context.Context, day time.Time) ([]app.RetentionYear, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, name, retain_until FROM fiscal_year WHERE retain_until = $1::date ORDER BY number`, day.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.RetentionYear
	for rows.Next() {
		var y app.RetentionYear
		if err := rows.Scan(&y.ID, &y.Name, &y.RetainUntil); err != nil {
			return nil, err
		}
		out = append(out, y)
	}
	return out, rows.Err()
}

// Admins は有効な管理者の人 id を返す。
func (s *RetentionNoticeStore) Admins(ctx context.Context) ([]uuid.UUID, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id FROM person WHERE is_admin AND status = 'active' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ClaimRetentionNotice は予告を一人一年度に一度だけ記録する。すでにあれば false。
func (s *RetentionNoticeStore) ClaimRetentionNotice(ctx context.Context, yearID, personID uuid.UUID, at time.Time) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `INSERT INTO retention_notice_sent (fiscal_year_id, person_id, sent_at) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, yearID, personID, at)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}
