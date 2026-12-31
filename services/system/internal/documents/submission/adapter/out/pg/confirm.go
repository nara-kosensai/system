package pg

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/services/system/internal/documents/submission/app"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// Holders は参加の、役割ごとの人（今の名簿）を返す。supervising_teacher は担当教員（participation_advisor）。
func (s *Store) Holders(ctx context.Context, participationID uuid.UUID, roles []string) (map[string][]uuid.UUID, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT m.role, m.person_id FROM membership m
WHERE m.participation_id = $1 AND m.role = ANY ($2::text[])
UNION ALL
SELECT 'supervising_teacher', a.person_id FROM participation_advisor a
WHERE a.participation_id = $1 AND 'supervising_teacher' = ANY ($2::text[])
ORDER BY 1, 2`, participationID, roles)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]uuid.UUID{}
	for rows.Next() {
		var role string
		var person uuid.UUID
		if err := rows.Scan(&role, &person); err != nil {
			return nil, err
		}
		out[role] = append(out[role], person)
	}
	return out, rows.Err()
}

// ConfirmationsOf は提出の確認の記録（確認した人の時刻と同意した文）を返す。
func (s *Store) ConfirmationsOf(ctx context.Context, submissionID uuid.UUID) (map[uuid.UUID]app.Confirmation, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT person_id, confirmed_at, pledges FROM submission_confirmation WHERE submission_id = $1`, submissionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]app.Confirmation{}
	for rows.Next() {
		var person uuid.UUID
		var c app.Confirmation
		if err := rows.Scan(&person, &c.At, &c.Pledges); err != nil {
			return nil, err
		}
		out[person] = c
	}
	return out, rows.Err()
}

// AddConfirmation は確認の記録を一件書く。同じ人の記録があれば、同意した文と時刻を新しいものにする。
func (s *Store) AddConfirmation(ctx context.Context, submissionID, personID uuid.UUID, at time.Time, pledges []string) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO submission_confirmation (submission_id, person_id, confirmed_at, pledges) VALUES ($1, $2, $3, $4)
ON CONFLICT (submission_id, person_id) DO UPDATE SET confirmed_at = EXCLUDED.confirmed_at, pledges = EXCLUDED.pledges`,
		submissionID, personID, at, nonNilStrings(pledges))
	return err
}

// AddRevisionConfirmations は改訂の確認の記録を書く（提出のとき。書いたあとは変えない）。
func (s *Store) AddRevisionConfirmations(ctx context.Context, revisionID uuid.UUID, list []app.RevisionConfirmation) error {
	for _, c := range list {
		if _, err := s.q(ctx).Exec(ctx, `INSERT INTO revision_confirmation (revision_id, person_id, roles, pledges, confirmed_at) VALUES ($1, $2, $3, $4, $5)`,
			revisionID, c.PersonID, nonNilStrings(c.Roles), nonNilStrings(c.Pledges), c.ConfirmedAt); err != nil {
			return err
		}
	}
	return nil
}

// RevisionConfirmations は提出の改訂ごとの確認の記録を、改訂の番号の順に返す（名前は入れない）。
func (s *Store) RevisionConfirmations(ctx context.Context, submissionID uuid.UUID) ([]app.RevisionConfirmation, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT c.revision_id, c.person_id, c.roles, c.pledges, c.confirmed_at
FROM revision_confirmation c JOIN revision rv ON rv.id = c.revision_id
WHERE rv.submission_id = $1 ORDER BY rv.number, c.person_id`, submissionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.RevisionConfirmation{}
	for rows.Next() {
		var c app.RevisionConfirmation
		if err := rows.Scan(&c.RevisionID, &c.PersonID, &c.Roles, &c.Pledges, &c.ConfirmedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// nonNilStrings は文字列の配列を、NULL にしない配列にする（nil は空の配列）。
func nonNilStrings(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// ClearConfirmations は提出の確認の記録を消す。
func (s *Store) ClearConfirmations(ctx context.Context, submissionID uuid.UUID) error {
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM submission_confirmation WHERE submission_id = $1`, submissionID)
	return err
}

// LockSubmission は提出を行ロック（FOR UPDATE）して返す。確認の記録の書き込みを、同じ提出で直列にする。
func (s *Store) LockSubmission(ctx context.Context, id uuid.UUID) (app.Submission, error) {
	v, err := scanSubmission(s.q(ctx).QueryRow(ctx, `SELECT `+submissionCols+` FROM submission WHERE id = $1 FOR UPDATE`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Submission{}, domain.ErrNotFound
	}
	return v, err
}

// ConfirmTaskExists は確認の「やること」が、この版・人で作られているかを返す。
func (s *Store) ConfirmTaskExists(ctx context.Context, submissionID uuid.UUID, version int, personID uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM confirm_task WHERE submission_id = $1 AND version = $2 AND person_id = $3)`,
		submissionID, version, personID).Scan(&ok)
	return ok, err
}

// AddConfirmTask は確認の「やること」の対応表に一件足す。
func (s *Store) AddConfirmTask(ctx context.Context, t app.ConfirmTask) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO confirm_task (submission_id, version, person_id, item_id, created_at) VALUES ($1, $2, $3, $4, $5)`,
		t.SubmissionID, t.Version, t.PersonID, t.ItemID, t.At)
	return err
}

// OpenConfirmTaskItems は未完了の確認の「やること」の受信箱の項目の ID を返す。
func (s *Store) OpenConfirmTaskItems(ctx context.Context, f app.ConfirmTaskFilter) ([]uuid.UUID, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT t.item_id FROM confirm_task t JOIN inbox_item i ON i.id = t.item_id
WHERE i.done_at IS NULL
  AND ($1::uuid IS NULL OR t.submission_id = $1)
  AND ($2::uuid IS NULL OR t.person_id = $2)`, f.SubmissionID, f.PersonID)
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
