package pg

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fumikun/hr/libs/go/rp/sessions"
)

// Entra のアカウント（tid・oid）と人の対応（person_microsoft）。KOS と POS で共用する。

var _ sessions.LinkStore = (*Store)(nil)

// uniqueViolation は PostgreSQL の一意制約の違反（23505）かを返す。
func uniqueViolation(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

func (s *Store) MicrosoftPerson(ctx context.Context, tenant, oid uuid.UUID) (uuid.UUID, bool, error) {
	var id uuid.UUID
	err := s.q(ctx).QueryRow(ctx, `SELECT person_id FROM person_microsoft WHERE tenant = $1 AND oid = $2`, tenant, oid).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	return id, true, nil
}

// LockPersonByEmail は、メールが一致する人を行ロックする（最大2行。n が2以上なら、一致が曖昧）。
func (s *Store) LockPersonByEmail(ctx context.Context, email string) (uuid.UUID, string, int, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, status FROM person WHERE lower(email) = $1 ORDER BY id LIMIT 2 FOR UPDATE`, email)
	if err != nil {
		return uuid.Nil, "", 0, err
	}
	defer rows.Close()
	var id uuid.UUID
	var status string
	n := 0
	for rows.Next() {
		n++
		if n == 1 {
			if err := rows.Scan(&id, &status); err != nil {
				return uuid.Nil, "", 0, err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return uuid.Nil, "", 0, err
	}
	return id, status, n, nil
}

func (s *Store) LockPerson(ctx context.Context, id uuid.UUID) error {
	var one int
	err := s.q(ctx).QueryRow(ctx, `SELECT 1 FROM person WHERE id = $1 FOR UPDATE`, id).Scan(&one)
	return notFound(err)
}

func (s *Store) CountMicrosoftLinks(ctx context.Context, tenant, person uuid.UUID) (int, error) {
	var n int
	err := s.q(ctx).QueryRow(ctx, `SELECT count(*) FROM person_microsoft WHERE tenant = $1 AND person_id = $2`, tenant, person).Scan(&n)
	return n, err
}

func (s *Store) InsertMicrosoftLink(ctx context.Context, tenant, oid, person uuid.UUID, now time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO person_microsoft (tenant, oid, person_id, linked_at) VALUES ($1, $2, $3, $4)`,
		tenant, oid, person, now)
	if uniqueViolation(err) {
		return sessions.ErrMicrosoftLinkRace
	}
	return err
}
