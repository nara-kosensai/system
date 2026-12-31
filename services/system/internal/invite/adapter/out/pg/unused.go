package pg

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fumikun/hr/services/system/internal/invite/app"
)

// MarkCodeUsed は、人が招待コードを最初に使った時刻を残す。
func (s *Store) MarkCodeUsed(ctx context.Context, person uuid.UUID, now time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE person SET invite_code_used_at = $2 WHERE id = $1 AND invite_code_used_at IS NULL`, person, now)
	return err
}

// unusedWhere は、一度もコードを使っていない人の条件（一覧と、消す直前の確かめで同じものを使う）。
const unusedWhere = `p.invite_code_used_at IS NULL AND NOT p.is_admin AND p.status <> 'dormant'`

// soleRepresentative は、動いている参加に、ほかの代表者（退会した人は除く）がいない代表者か。privacy の退会と同じ条件。
const soleRepresentative = `EXISTS (
  SELECT 1 FROM membership m
  JOIN participation pa ON pa.id = m.participation_id
  JOIN fiscal_year fy ON fy.id = pa.fiscal_year_id
  WHERE m.person_id = p.id AND m.role = 'representative'
    AND fy.status <> 'archived' AND pa.status NOT IN ('rejected', 'ended', 'settled')
    AND NOT EXISTS (SELECT 1 FROM membership o JOIN person op ON op.id = o.person_id
      WHERE o.participation_id = m.participation_id AND o.role = 'representative' AND o.person_id <> p.id AND op.status <> 'dormant'))`

// Unused は、一度もコードを使っていない人（名前の順）。
func (s *Store) Unused(ctx context.Context, except uuid.UUID) ([]app.UnusedPerson, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT p.id, p.display_name, p.email, p.affiliation,
  ARRAY(SELECT d.name FROM staff_assignment sa JOIN department d ON d.id = sa.department_id
          JOIN fiscal_year fy ON fy.id = sa.fiscal_year_id WHERE sa.person_id = p.id AND fy.is_current ORDER BY d.name)
  || ARRAY(SELECT DISTINCT pa.name FROM membership m JOIN participation pa ON pa.id = m.participation_id
          JOIN fiscal_year fy ON fy.id = pa.fiscal_year_id WHERE m.person_id = p.id AND fy.is_current ORDER BY pa.name)
  || ARRAY(SELECT DISTINCT pa.name FROM participation_advisor a JOIN participation pa ON pa.id = a.participation_id
          JOIN fiscal_year fy ON fy.id = pa.fiscal_year_id WHERE a.person_id = p.id AND fy.is_current ORDER BY pa.name),
  `+soleRepresentative+`
FROM person p WHERE `+unusedWhere+` AND p.id <> $1 ORDER BY p.display_name, p.id`, except)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.UnusedPerson
	for rows.Next() {
		var u app.UnusedPerson
		if err := rows.Scan(&u.ID, &u.DisplayName, &u.Email, &u.Affiliation, &u.Belongs, &u.SoleRepresentative); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// DeleteUnused は、条件を確かめ直して人を消す（取引の中で呼ぶ）。旧 users の行がある人は、そちらを消すと person も消える。
func (s *Store) DeleteUnused(ctx context.Context, person uuid.UUID) (app.UnusedPerson, error) {
	q := s.q(ctx)
	u := app.UnusedPerson{ID: person}
	var legacy *int
	// 行を押さえる。同時にコードを使い始めた人は、どちらかが待つ
	err := q.QueryRow(ctx, `SELECT p.display_name, p.email, p.affiliation, p.legacy_id FROM person p WHERE p.id = $1 AND `+unusedWhere+` FOR UPDATE`, person).
		Scan(&u.DisplayName, &u.Email, &u.Affiliation, &legacy)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, app.ErrNotUnused
	}
	if err != nil {
		return u, err
	}
	// 代表者の増減は直列にする（directory の LockRepresentatives と同じ鍵。参加の順に取る）
	if _, err := q.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('representatives:' || x.id, 0))
FROM (SELECT participation_id::text AS id FROM membership WHERE person_id = $1 AND role = 'representative' ORDER BY 1) x`, person); err != nil {
		return u, err
	}
	if err := q.QueryRow(ctx, `SELECT `+soleRepresentative+` FROM person p WHERE p.id = $1`, person).Scan(&u.SoleRepresentative); err != nil {
		return u, err
	}
	if u.SoleRepresentative {
		return u, app.ErrSoleRepresentative
	}
	if legacy != nil {
		_, err = q.Exec(ctx, `DELETE FROM users WHERE id = $1`, *legacy)
	} else {
		_, err = q.Exec(ctx, `DELETE FROM person WHERE id = $1`, person)
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) && (pg.Code == "23503" || pg.Code == "23001") {
		return u, app.ErrHasRecords
	}
	return u, err
}
