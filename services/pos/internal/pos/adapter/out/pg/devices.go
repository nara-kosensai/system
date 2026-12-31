package pg

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/services/pos/internal/pos/app"
	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

func (s *Store) InsertPairing(ctx context.Context, p app.Pairing, now time.Time) error {
	if _, err := s.q(ctx).Exec(ctx, `DELETE FROM pos_device_pairing WHERE expires_at <= $1`, now); err != nil {
		return err
	}
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO pos_device_pairing (id, shop_id, purpose, name, code_hash, created_by, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)`, p.ID, p.ShopID, p.Purpose, p.Name, p.CodeHash, p.CreatedBy, p.ExpiresAt)
	if uniqueViolation(err, "pos_device_pairing_code_hash_key") {
		return domain.ErrCodeTaken
	}
	return err
}

func (s *Store) TakePairing(ctx context.Context, codeHash []byte, now time.Time) (*app.Pairing, error) {
	var p app.Pairing
	var purpose string
	var by *uuid.UUID
	err := s.q(ctx).QueryRow(ctx, `DELETE FROM pos_device_pairing WHERE code_hash = $1 AND expires_at > $2
RETURNING id, shop_id, purpose, name, created_by, expires_at`, codeHash, now).Scan(&p.ID, &p.ShopID, &purpose, &p.Name, &by, &p.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.Purpose = domain.Purpose(purpose)
	if by != nil {
		p.CreatedBy = *by
	}
	return &p, nil
}

func (s *Store) InsertDevice(ctx context.Context, d app.Device, tokenHash []byte) error {
	var by *uuid.UUID
	if d.CreatedBy != nil && *d.CreatedBy != uuid.Nil {
		by = d.CreatedBy
	}
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO pos_device (id, shop_id, purpose, name, token_hash, created_by, expires_at, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, d.ID, d.ShopID, d.Purpose, d.Name, tokenHash, by, d.ExpiresAt, d.CreatedAt)
	return err
}

const deviceCols = `id, shop_id, purpose, name, created_by, last_seen_at, expires_at, revoked_at, created_at`

func scanDevice(r pgx.Row) (app.Device, error) {
	var d app.Device
	var purpose string
	err := r.Scan(&d.ID, &d.ShopID, &purpose, &d.Name, &d.CreatedBy, &d.LastSeenAt, &d.ExpiresAt, &d.RevokedAt, &d.CreatedAt)
	d.Purpose = domain.Purpose(purpose)
	return d, err
}

func (s *Store) DeviceByToken(ctx context.Context, tokenHash []byte, now time.Time) (*app.Device, error) {
	d, err := scanDevice(s.q(ctx).QueryRow(ctx, `SELECT `+deviceCols+` FROM pos_device
WHERE token_hash = $1 AND revoked_at IS NULL AND expires_at > $2`, tokenHash, now))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func (s *Store) TouchDevice(ctx context.Context, id uuid.UUID, at time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE pos_device SET last_seen_at = $2 WHERE id = $1`, id, at)
	return err
}

func (s *Store) Devices(ctx context.Context, shop uuid.UUID) ([]app.Device, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+deviceCols+` FROM pos_device WHERE shop_id = $1 ORDER BY created_at DESC LIMIT 100`, shop)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.Device, error) { return scanDevice(r) })
}

func (s *Store) CountActiveDevices(ctx context.Context, shop uuid.UUID, now time.Time) (int, error) {
	var n int
	err := s.q(ctx).QueryRow(ctx, `SELECT count(*) FROM pos_device WHERE shop_id = $1 AND revoked_at IS NULL AND expires_at > $2`,
		shop, now).Scan(&n)
	return n, err
}

func (s *Store) RevokeDevice(ctx context.Context, shop, id uuid.UUID, at time.Time) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `UPDATE pos_device SET revoked_at = $3, updated_at = now()
WHERE shop_id = $1 AND id = $2 AND revoked_at IS NULL`, shop, id, at)
	return tag.RowsAffected() > 0, err
}
