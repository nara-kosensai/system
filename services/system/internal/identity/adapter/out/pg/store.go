// Package pg は identity の永続化を PostgreSQL で行う。
package pg

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	sessionpg "github.com/fumikun/hr/libs/go/rp/sessions/pg"
	"github.com/fumikun/hr/services/system/internal/identity/app"
	"github.com/fumikun/hr/services/system/internal/identity/domain"
)

// Store は app.Store の実装。
type Store struct {
	// セッション・pre_session・jti（POS と共通）
	*sessionpg.Store
	R *tx.PgxRunner
}

func NewStore(r *tx.PgxRunner) *Store { return &Store{Store: sessionpg.NewStore(r), R: r} }

var _ app.Store = (*Store)(nil)

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}

func mustOne(n int64) error {
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// ActingPerson は、管理者のセッションが代理している人を返す（代理操作の行がなければ ok が false）。
func (s *Store) ActingPerson(ctx context.Context, sessionID uuid.UUID) (uuid.UUID, bool, error) {
	var id uuid.UUID
	err := s.q(ctx).QueryRow(ctx, `SELECT person_id FROM session_acting WHERE session_id = $1`, sessionID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	return id, err == nil, err
}

// SetActing は代理操作の行を作る（あれば代わりに入れる）。
func (s *Store) SetActing(ctx context.Context, sessionID, personID uuid.UUID, now time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO session_acting (session_id, person_id, started_at) VALUES ($1, $2, $3)
ON CONFLICT (session_id) DO UPDATE SET person_id = EXCLUDED.person_id, started_at = EXCLUDED.started_at`, sessionID, personID, now)
	return err
}

// ClearActing は代理操作の行を消す（なければ何もしない）。
func (s *Store) ClearActing(ctx context.Context, sessionID uuid.UUID) error {
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM session_acting WHERE session_id = $1`, sessionID)
	return err
}

func (s *Store) PersonByEmail(ctx context.Context, email string) (*domain.Person, error) {
	return sessionpg.ScanPerson(s.q(ctx).QueryRow(ctx, `SELECT `+sessionpg.PersonCols+` FROM person WHERE email = lower($1)`, email))
}

func (s *Store) SetStatus(ctx context.Context, id uuid.UUID, st domain.Status) error {
	t, err := s.q(ctx).Exec(ctx, `UPDATE person SET status = $2, version = version + 1, updated_at = now() WHERE id = $1`, id, string(st))
	if err != nil {
		return err
	}
	return mustOne(t.RowsAffected())
}

// UpdatePersonProfile はメールと表示名を変える（Kosensai ID の写し）。メールの一意制約に当たれば ErrEmailTaken 相当の err を返す。
func (s *Store) UpdatePersonProfile(ctx context.Context, id uuid.UUID, email, displayName string) error {
	t, err := s.q(ctx).Exec(ctx, `UPDATE person SET email = lower($2), display_name = $3, version = version + 1, updated_at = now() WHERE id = $1`, id, email, displayName)
	if err != nil {
		return err
	}
	return mustOne(t.RowsAffected())
}

func (s *Store) RevokeAllSessions(ctx context.Context, personID uuid.UUID, now time.Time) (int, error) {
	t, err := s.q(ctx).Exec(ctx, `UPDATE session SET revoked_at = $2 WHERE person_id = $1 AND revoked_at IS NULL`, personID, now)
	return int(t.RowsAffected()), err
}

// Cleanup は期限切れの行を消す（定期実行）。
func (s *Store) Cleanup(ctx context.Context, now time.Time) error {
	for _, q := range []string{
		`DELETE FROM pre_session WHERE expires_at < $1::timestamptz`,
		`DELETE FROM rate_limit WHERE window_start < $1::timestamptz - interval '1 day'`,
		`DELETE FROM session WHERE expires_at < $1::timestamptz - interval '30 days' OR revoked_at < $1::timestamptz - interval '30 days'`,
	} {
		if _, err := s.q(ctx).Exec(ctx, q, now); err != nil {
			return fmt.Errorf("cleanup: %w", err)
		}
	}
	return nil
}

// CleanupJTI は期限の切れた jti を消す。
func (s *Store) CleanupJTI(ctx context.Context, now time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM rp_received_jti WHERE expires_at < $1`, now)
	return err
}
