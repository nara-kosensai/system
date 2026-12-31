// Package pg は2段階認証（TOTP）の永続化（SPEC-05 §4）。
package pg

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/accounts/internal/totp/app"
	"github.com/fumikun/hr/services/accounts/internal/totp/domain"
)

// Store は app.Store の実装。
type Store struct{ R *tx.PgxRunner }

// NewStore は Store を作る。
func NewStore(r *tx.PgxRunner) *Store { return &Store{R: r} }

var _ app.Store = (*Store)(nil)

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

func (s *Store) Factor(ctx context.Context, person uuid.UUID) (*app.Factor, error) {
	var f app.Factor
	err := s.q(ctx).QueryRow(ctx, `SELECT person_id, secret_enc, last_used_step, failed_count, locked_until, confirmed_at, created_at
FROM totp_factor WHERE person_id = $1`, person).Scan(&f.PersonID, &f.SecretEnc, &f.LastUsedStep, &f.FailedCount, &f.LockedUntil, &f.ConfirmedAt, &f.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &f, nil
}

func (s *Store) PutPending(ctx context.Context, f app.Factor) error {
	// 未確定のものだけ作り直す。確定済みは ON CONFLICT で触らず、呼び出し側（Begin）が先に弾く
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO totp_factor (person_id, secret_enc, created_at) VALUES ($1, $2, $3)
ON CONFLICT (person_id) DO UPDATE SET secret_enc = EXCLUDED.secret_enc, created_at = EXCLUDED.created_at,
  failed_count = 0, locked_until = NULL, last_used_step = NULL
WHERE totp_factor.confirmed_at IS NULL`, f.PersonID, f.SecretEnc, f.CreatedAt)
	return err
}

func (s *Store) Confirm(ctx context.Context, person uuid.UUID, at time.Time, codes [][]byte) error {
	if _, err := s.q(ctx).Exec(ctx, `UPDATE totp_factor SET confirmed_at = $2, failed_count = 0, locked_until = NULL
WHERE person_id = $1 AND confirmed_at IS NULL`, person, at); err != nil {
		return err
	}
	return s.insertCodes(ctx, person, codes, 1)
}

func (s *Store) SetFailure(ctx context.Context, person uuid.UUID, failed int, lockedUntil *time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE totp_factor SET failed_count = $2, locked_until = $3 WHERE person_id = $1`, person, failed, lockedUntil)
	return err
}

func (s *Store) Delete(ctx context.Context, person uuid.UUID) error {
	if _, err := s.q(ctx).Exec(ctx, `DELETE FROM recovery_code WHERE person_id = $1`, person); err != nil {
		return err
	}
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM totp_factor WHERE person_id = $1`, person)
	return err
}

func (s *Store) ReplaceCodes(ctx context.Context, person uuid.UUID, codes [][]byte) error {
	var gen int
	if err := s.q(ctx).QueryRow(ctx, `SELECT COALESCE(MAX(generation), 0) FROM recovery_code WHERE person_id = $1`, person).Scan(&gen); err != nil {
		return err
	}
	// 古い世代は消す（05-FR-09）。新しい世代を入れる
	if _, err := s.q(ctx).Exec(ctx, `DELETE FROM recovery_code WHERE person_id = $1`, person); err != nil {
		return err
	}
	return s.insertCodes(ctx, person, codes, gen+1)
}

func (s *Store) insertCodes(ctx context.Context, person uuid.UUID, codes [][]byte, gen int) error {
	for _, h := range codes {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if _, err := s.q(ctx).Exec(ctx, `INSERT INTO recovery_code (id, person_id, code_hash, generation) VALUES ($1, $2, $3, $4)`,
			id, person, h, gen); err != nil {
			return err
		}
	}
	return nil
}

// AcceptStep は受け付けたステップを記録し、失敗の回数と止めた期限を戻す（05-FR-05, 05-FR-07）。
func (s *Store) AcceptStep(ctx context.Context, person uuid.UUID, step int64) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE totp_factor SET last_used_step = $2, failed_count = 0, locked_until = NULL WHERE person_id = $1`, person, step)
	return err
}

// ConsumeRecoveryCode は現行の世代の未使用のコードを1つ使用済みにする（05-FR-08）。
func (s *Store) ConsumeRecoveryCode(ctx context.Context, person uuid.UUID, hash []byte, now time.Time) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `UPDATE recovery_code SET used_at = $3
WHERE person_id = $1 AND code_hash = $2 AND used_at IS NULL
  AND generation = (SELECT MAX(generation) FROM recovery_code WHERE person_id = $1)`, person, hash, now)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// UnusedCodes は現行の世代の未使用のリカバリーコードの数を返す。
func (s *Store) UnusedCodes(ctx context.Context, person uuid.UUID) (int, error) {
	var n int
	err := s.q(ctx).QueryRow(ctx, `SELECT count(*) FROM recovery_code WHERE person_id = $1 AND used_at IS NULL
  AND generation = (SELECT MAX(generation) FROM recovery_code WHERE person_id = $1)`, person).Scan(&n)
	return n, err
}
