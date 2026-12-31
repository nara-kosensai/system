// Package pg は AI アプリ（MCP）の接続の永続化（mcp_connection）。秘密の値は SHA-256 だけを持つ。
package pg

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/mcp/app"
	"github.com/fumikun/hr/services/system/internal/mcp/domain"
)

// Store は app.Store の実装。
type Store struct{ R *tx.PgxRunner }

var _ app.Store = (*Store)(nil)

// NewStore は Store を作る。
func NewStore(r *tx.PgxRunner) *Store { return &Store{R: r} }

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

const cols = `id, person_id, redirect_uri, code_challenge, code_hash, code_expires_at, access_hash, access_expires_at,
  refresh_hash, refresh_prev_hash, refresh_expires_at, created_at, last_used_at, revoked_at`

func scanRow(row interface{ Scan(...any) error }) (app.Row, error) {
	var r app.Row
	err := row.Scan(&r.ID, &r.PersonID, &r.RedirectURI, &r.CodeChallenge, &r.CodeHash, &r.CodeExpiresAt, &r.AccessHash, &r.AccessExpiresAt,
		&r.RefreshHash, &r.RefreshPrevHash, &r.RefreshExpiresAt, &r.CreatedAt, &r.LastUsedAt, &r.RevokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, domain.ErrNotFound
	}
	return r, err
}

func (s *Store) one(ctx context.Context, sql string, args ...any) (app.Row, error) {
	return scanRow(s.q(ctx).QueryRow(ctx, `SELECT `+cols+` FROM mcp_connection `+sql, args...))
}

func (s *Store) InsertCode(ctx context.Context, r app.Row) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO mcp_connection (id, person_id, redirect_uri, code_hash, code_challenge, code_expires_at, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)`, r.ID, r.PersonID, r.RedirectURI, r.CodeHash, r.CodeChallenge, r.CodeExpiresAt, r.CreatedAt)
	return err
}

func (s *Store) LockByCode(ctx context.Context, h []byte) (app.Row, error) {
	return s.one(ctx, `WHERE code_hash = $1 FOR UPDATE`, h)
}

func (s *Store) LockByRefresh(ctx context.Context, h []byte) (app.Row, error) {
	return s.one(ctx, `WHERE refresh_hash = $1 FOR UPDATE`, h)
}

func (s *Store) LockByPrevRefresh(ctx context.Context, h []byte) (app.Row, error) {
	return s.one(ctx, `WHERE refresh_prev_hash = $1 FOR UPDATE`, h)
}

func (s *Store) ByAccess(ctx context.Context, h []byte) (app.Row, error) {
	return s.one(ctx, `WHERE access_hash = $1`, h)
}

func (s *Store) UseCode(ctx context.Context, id uuid.UUID) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE mcp_connection SET code_hash = NULL WHERE id = $1`, id)
	return err
}

func (s *Store) SetTokens(ctx context.Context, id uuid.UUID, t app.Tokens, prev []byte) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE mcp_connection SET access_hash = $2, access_expires_at = $3, refresh_hash = $4,
  refresh_prev_hash = $5, refresh_expires_at = $6 WHERE id = $1`, id, t.AccessHash, t.AccessExpires, t.RefreshHash, prev, t.RefreshExpires)
	return err
}

// TouchUsed は最後の利用の時刻を、5分に一度だけ書く（書き込みを減らす）。
func (s *Store) TouchUsed(ctx context.Context, id uuid.UUID, now time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE mcp_connection SET last_used_at = $2 WHERE id = $1
  AND (last_used_at IS NULL OR last_used_at < $2::timestamptz - interval '5 minutes')`, id, now)
	return err
}

func (s *Store) List(ctx context.Context, person uuid.UUID, now time.Time) ([]app.Row, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+cols+` FROM mcp_connection
WHERE person_id = $1 AND revoked_at IS NULL AND access_hash IS NOT NULL AND refresh_expires_at > $2
ORDER BY created_at DESC LIMIT 100`, person, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.Row
	for rows.Next() {
		r, err := scanRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) Revoke(ctx context.Context, person, id uuid.UUID, now time.Time) error {
	// 他人のものは、無いものとして扱う（行レベルセキュリティでも、人を引数で絞る）
	var one int
	err := s.q(ctx).QueryRow(ctx, `SELECT 1 FROM mcp_connection WHERE id = $1 AND person_id = $2`, id, person).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	if err != nil {
		return err
	}
	_, err = s.q(ctx).Exec(ctx, `UPDATE mcp_connection SET revoked_at = COALESCE(revoked_at, $3) WHERE id = $1 AND person_id = $2`, id, person, now)
	return err
}

func (s *Store) RevokeAll(ctx context.Context, person uuid.UUID, now time.Time) (int, error) {
	t, err := s.q(ctx).Exec(ctx, `UPDATE mcp_connection SET revoked_at = $2 WHERE person_id = $1 AND revoked_at IS NULL`, person, now)
	return int(t.RowsAffected()), err
}

// Cleanup は消してよい行を消す。期限切れ・取り消しから7日を過ぎた行と、期限切れで使わなかった認可コードの行。
func (s *Store) Cleanup(ctx context.Context, now time.Time) (int64, error) {
	t, err := s.q(ctx).Exec(ctx, `DELETE FROM mcp_connection WHERE
  (revoked_at IS NOT NULL AND revoked_at < $1::timestamptz - interval '7 days')
  OR (refresh_expires_at IS NOT NULL AND refresh_expires_at < $1::timestamptz - interval '7 days')
  OR (access_hash IS NULL AND code_expires_at < $1::timestamptz - interval '7 days')
  OR (code_hash IS NOT NULL AND code_expires_at < $1::timestamptz)`, now)
	return t.RowsAffected(), err
}
