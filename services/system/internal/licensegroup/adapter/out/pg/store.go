// Package pg は licensegroup の永続化（名簿・高実の所属）。
// 高実の所属は今の年度のスタッフの所属を読む（年度は持たない。今の年度がなければ高実は空）。
package pg

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/licensegroup/app"
	"github.com/fumikun/hr/services/system/internal/licensegroup/domain"
)

// Store は app.Store の実装。
type Store struct{ R *tx.PgxRunner }

var _ app.Store = (*Store)(nil)

// NewStore は Store を作る。
func NewStore(r *tx.PgxRunner) *Store { return &Store{R: r} }

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

// Membership は人の今の所属（高実は今の年度のスタッフの所属。名簿の組と役職）。
func (s *Store) Membership(ctx context.Context, person uuid.UUID) (app.Membership, error) {
	m := app.Membership{Roster: map[string]string{}}
	var position string
	err := s.q(ctx).QueryRow(ctx, `SELECT sa.position FROM staff_assignment sa
JOIN fiscal_year fy ON fy.id = sa.fiscal_year_id AND fy.is_current
WHERE sa.person_id = $1
LIMIT 1`, person).Scan(&position)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return m, err
	default:
		m.Committee = true
	}
	rows, err := s.q(ctx).Query(ctx, `SELECT group_code, title FROM license_group_member WHERE person_id = $1`, person)
	if err != nil {
		return m, err
	}
	defer rows.Close()
	for rows.Next() {
		var g, t string
		if err := rows.Scan(&g, &t); err != nil {
			return m, err
		}
		m.Roster[g] = t
	}
	return m, rows.Err()
}

// EnsureUser は人に利用者の行がなければ作る（00112 の関数。人の legacy_id がなく、同じメールの利用者もいないとき）。
func (s *Store) EnsureUser(ctx context.Context, person uuid.UUID) error {
	_, err := s.q(ctx).Exec(ctx, `SELECT ensure_user_for_person($1)`, person)
	return err
}

// UpsertMember は名簿に人を足す（同じ人・組なら役職を変える）。
func (s *Store) UpsertMember(ctx context.Context, group string, person uuid.UUID, title string, now time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO license_group_member (group_code, person_id, title, created_at, updated_at)
VALUES ($1, $2, $3, $4, $4)
ON CONFLICT (group_code, person_id) DO UPDATE SET title = EXCLUDED.title, updated_at = EXCLUDED.updated_at`,
		group, person, title, now)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && (pg.Code == "23503" || pg.Code == "23514") {
		return domain.ErrInvalid
	}
	return err
}
