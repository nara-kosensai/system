package pg

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fumikun/hr/services/system/internal/directory/app"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

func (s *Store) PersonIsTeacher(ctx context.Context, personID uuid.UUID) (bool, error) {
	var aff string
	err := s.q(ctx).QueryRow(ctx, `SELECT affiliation FROM person WHERE id = $1`, personID).Scan(&aff)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, domain.ErrNotFound
	}
	if err != nil {
		return false, err
	}
	return aff == "teacher", nil
}

// SetAdvisors は担当教員を置き換える。同じトランザクションの中で呼ぶ（外から Runner で囲まれる）。
// 一人一参加の確かめは呼び出し側（directory の SetAdvisors）で行う。
func (s *Store) SetAdvisors(ctx context.Context, participationID, fiscalYearID uuid.UUID, personIDs []uuid.UUID) error {
	q := s.q(ctx)
	if _, err := q.Exec(ctx, `DELETE FROM participation_advisor WHERE participation_id = $1`, participationID); err != nil {
		return err
	}
	for _, id := range personIDs {
		if _, err := q.Exec(ctx, `INSERT INTO participation_advisor (participation_id, person_id, fiscal_year_id) VALUES ($1, $2, $3)`,
			participationID, id, fiscalYearID); err != nil {
			return err
		}
	}
	return nil
}

// LockAdvisorYear は年度の担当の書き込みを、トランザクションの終わりまで直列にする。
func (s *Store) LockAdvisorYear(ctx context.Context, fiscalYearID uuid.UUID) error {
	_, err := s.q(ctx).Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('advisor-year:' || $1::text, 0))`, fiscalYearID)
	return err
}

func (s *Store) AdvisesOther(ctx context.Context, personID, fiscalYearID, participationID uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM participation_advisor WHERE person_id = $1 AND fiscal_year_id = $2 AND participation_id <> $3)`,
		personID, fiscalYearID, participationID).Scan(&ok)
	return ok, err
}

func (s *Store) ActivePersonException(ctx context.Context, fiscalYearID uuid.UUID, rule string, personID uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM person_rule_exception WHERE fiscal_year_id = $1 AND rule = $2 AND person_id = $3 AND revoked_at IS NULL)`,
		fiscalYearID, rule, personID).Scan(&ok)
	return ok, err
}

// GrantPersonException は例外を書く。有効なものが既にあれば app.ErrExceptionExists。
func (s *Store) GrantPersonException(ctx context.Context, e app.PersonRuleException) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO person_rule_exception (id, fiscal_year_id, rule, person_id, reason, granted_by, granted_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)`, e.ID, e.FiscalYearID, e.Rule, e.PersonID, e.Reason, e.GrantedBy, e.GrantedAt)
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return app.ErrExceptionExists
	}
	return err
}

func (s *Store) PersonExceptions(ctx context.Context, fiscalYearID uuid.UUID) ([]app.PersonRuleException, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT e.id, e.fiscal_year_id, e.rule, e.person_id, p.display_name, e.reason, e.granted_by, e.granted_at, e.revoked_at
FROM person_rule_exception e JOIN person p ON p.id = e.person_id WHERE e.fiscal_year_id = $1 ORDER BY e.granted_at, e.id`, fiscalYearID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.PersonRuleException
	for rows.Next() {
		var e app.PersonRuleException
		if err := rows.Scan(&e.ID, &e.FiscalYearID, &e.Rule, &e.PersonID, &e.DisplayName, &e.Reason, &e.GrantedBy, &e.GrantedAt, &e.RevokedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// RevokePersonException は有効な例外に取り消しの時刻を入れて、その例外を返す。なければ（取り消し済みも含む）domain.ErrNotFound。
func (s *Store) RevokePersonException(ctx context.Context, id uuid.UUID, at time.Time) (app.PersonRuleException, error) {
	var e app.PersonRuleException
	err := s.q(ctx).QueryRow(ctx, `UPDATE person_rule_exception SET revoked_at = $2 WHERE id = $1 AND revoked_at IS NULL
RETURNING id, fiscal_year_id, rule, person_id, reason, granted_by, granted_at, revoked_at`, id, at).
		Scan(&e.ID, &e.FiscalYearID, &e.Rule, &e.PersonID, &e.Reason, &e.GrantedBy, &e.GrantedAt, &e.RevokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.PersonRuleException{}, domain.ErrNotFound
	}
	return e, err
}

func (s *Store) Advisors(ctx context.Context, participationID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT person_id FROM participation_advisor WHERE participation_id = $1 ORDER BY person_id`, participationID)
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
