package pg

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
)

// UploadToken は、一度だけ使える送り先の一つ（値そのものは持たない）。
type UploadToken struct {
	PersonID, FiscalYearID, ReceiptID uuid.UUID
}

// UploadStore は一度だけの送り先の保存（mcp_upload_token）。
type UploadStore struct{ R *tx.PgxRunner }

// NewUploadStore は UploadStore を作る。
func NewUploadStore(r *tx.PgxRunner) *UploadStore { return &UploadStore{R: r} }

// Insert は送り先を一つ入れる（hash は値の SHA-256）。
func (s *UploadStore) Insert(ctx context.Context, hash []byte, t UploadToken, now, expires time.Time) error {
	return s.R.Run(tx.WithSystem(ctx), func(ctx context.Context) error {
		_, err := s.R.Querier(ctx).Exec(ctx, `INSERT INTO mcp_upload_token (token_hash, person_id, fiscal_year_id, receipt_id, expires_at, created_at)
VALUES ($1, $2, $3, $4, $5, $6)`, hash, t.PersonID, t.FiscalYearID, t.ReceiptID, expires, now)
		return err
	})
}

// Consume は、期限内で未使用の送り先を一度だけ使う（使ったことを記録する）。使えなければ ErrNotFound。
func (s *UploadStore) Consume(ctx context.Context, hash []byte, now time.Time) (UploadToken, error) {
	var t UploadToken
	err := s.R.Run(tx.WithSystem(ctx), func(ctx context.Context) error {
		return s.R.Querier(ctx).QueryRow(ctx, `UPDATE mcp_upload_token SET used_at = $2
WHERE token_hash = $1 AND used_at IS NULL AND expires_at > $2
RETURNING person_id, fiscal_year_id, receipt_id`, hash, now).Scan(&t.PersonID, &t.FiscalYearID, &t.ReceiptID)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return t, ErrUploadUnavailable
	}
	return t, err
}

// ErrUploadUnavailable は、送り先が使えない（ない・期限切れ・使い終わった）ときの値。
var ErrUploadUnavailable = errors.New("mcp: upload link unavailable")
