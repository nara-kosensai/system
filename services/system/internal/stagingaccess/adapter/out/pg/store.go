// Package pg はステージング環境に入れる人の永続化（staging_access_member・staging_access_guest・staging_access_sync）。
package pg

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/stagingaccess/app"
	"github.com/fumikun/hr/services/system/internal/stagingaccess/domain"
)

// Store は app.Store の実装。
type Store struct{ R *tx.PgxRunner }

var _ app.Store = (*Store)(nil)

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

// activeSQL は、Cloudflare に写す人か（停止・休眠・退会を除く。招待中の人は含む）
const activeSQL = `p.status IN ('active', 'invited')`

func (s *Store) Lock(ctx context.Context, group uuid.UUID) error {
	_, err := s.q(ctx).Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('staging_access:' || $1::text, 0))`, group.String())
	return err
}

func (s *Store) Members(ctx context.Context, group uuid.UUID) ([]app.Member, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT p.id, p.display_name, p.email, `+activeSQL+`, m.added_at
FROM staging_access_member m JOIN person p ON p.id = m.person_id WHERE m.group_id = $1 ORDER BY p.display_name, p.id`, group)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.Member, error) {
		var m app.Member
		err := r.Scan(&m.PersonID, &m.Name, &m.Email, &m.Active, &m.AddedAt)
		return m, err
	})
}

// Guests は外部の人（名前順）。Active は、同じメールの KOS の人が停止・休眠・退会でないこと（あとから KOS に登録された人の状態を見る）。
func (s *Store) Guests(ctx context.Context, group uuid.UUID) ([]app.Guest, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT g.id, g.name, g.email,
  NOT EXISTS (SELECT 1 FROM person p WHERE lower(p.email) = lower(g.email) AND p.status NOT IN ('active', 'invited')), g.added_at
FROM staging_access_guest g WHERE g.group_id = $1 ORDER BY g.name, g.id`, group)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.Guest, error) {
		var g app.Guest
		err := r.Scan(&g.ID, &g.Name, &g.Email, &g.Active, &g.AddedAt)
		return g, err
	})
}

func (s *Store) GuestExists(ctx context.Context, group uuid.UUID, email string) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staging_access_guest WHERE group_id = $1 AND lower(email) = lower($2))`, group, email).Scan(&ok)
	return ok, err
}

func (s *Store) PersonEmailExists(ctx context.Context, email string) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM person WHERE lower(email) = lower($1))`, email).Scan(&ok)
	return ok, err
}

func (s *Store) AddGuest(ctx context.Context, group uuid.UUID, g app.Guest) (bool, error) {
	t, err := s.q(ctx).Exec(ctx, `INSERT INTO staging_access_guest (id, group_id, email, name, added_at) VALUES ($1, $2, lower($3), $4, $5)
ON CONFLICT DO NOTHING`, g.ID, group, g.Email, g.Name, g.AddedAt)
	return t.RowsAffected() > 0, err
}

func (s *Store) RemoveGuest(ctx context.Context, group, guest uuid.UUID) (bool, error) {
	t, err := s.q(ctx).Exec(ctx, `DELETE FROM staging_access_guest WHERE group_id = $1 AND id = $2`, group, guest)
	return t.RowsAffected() > 0, err
}

func (s *Store) PersonActive(ctx context.Context, person uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT `+activeSQL+` FROM person p WHERE p.id = $1`, person).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, domain.ErrNotFound
	}
	return ok, err
}

func (s *Store) Add(ctx context.Context, group, person uuid.UUID, now time.Time) (bool, error) {
	t, err := s.q(ctx).Exec(ctx, `INSERT INTO staging_access_member (group_id, person_id, added_at) VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING`, group, person, now)
	return t.RowsAffected() > 0, err
}

func (s *Store) Remove(ctx context.Context, group, person uuid.UUID) (bool, error) {
	t, err := s.q(ctx).Exec(ctx, `DELETE FROM staging_access_member WHERE group_id = $1 AND person_id = $2`, group, person)
	return t.RowsAffected() > 0, err
}

func (s *Store) State(ctx context.Context, group uuid.UUID) (domain.State, error) {
	var st domain.State
	err := s.q(ctx).QueryRow(ctx, `SELECT emails_hash, synced_at, COALESCE(error, '') FROM staging_access_sync WHERE group_id = $1`, group).
		Scan(&st.Hash, &st.SyncedAt, &st.Error)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.State{}, nil
	}
	return st, err
}

func (s *Store) SaveState(ctx context.Context, group uuid.UUID, st domain.State) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO staging_access_sync (group_id, emails_hash, synced_at, error) VALUES ($1, $2, $3, NULLIF($4, ''))
ON CONFLICT (group_id) DO UPDATE SET emails_hash = EXCLUDED.emails_hash, synced_at = EXCLUDED.synced_at, error = EXCLUDED.error`,
		group, st.Hash, st.SyncedAt, st.Error)
	return err
}
