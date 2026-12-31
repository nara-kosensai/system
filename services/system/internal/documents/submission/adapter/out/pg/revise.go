package pg

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/services/system/internal/documents/submission/app"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// 公開後の編集（11-FR-82）の読み書き。

// ShareRequirement は要件の行を共有ロックする。公開後の編集（FOR NO KEY UPDATE）が終わるまで待つ。
func (s *Store) ShareRequirement(ctx context.Context, requirementID uuid.UUID) error {
	_, err := s.q(ctx).Exec(ctx, `SELECT 1 FROM requirement WHERE id = $1 FOR SHARE`, requirementID)
	return err
}

// FormDefinition は様式の版の定義と画面の定義を返す。
func (s *Store) FormDefinition(ctx context.Context, versionID uuid.UUID) (json.RawMessage, json.RawMessage, error) {
	var schema, ui string
	err := s.q(ctx).QueryRow(ctx, `SELECT schema::text, ui_schema::text FROM form_version WHERE id = $1`, versionID).Scan(&schema, &ui)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, domain.ErrNotFound
	}
	return json.RawMessage(schema), json.RawMessage(ui), err
}

// EarlierSchemas は、同じ様式の、この版より前の版の定義を返す。
func (s *Store) EarlierSchemas(ctx context.Context, versionID uuid.UUID) ([]json.RawMessage, error) {
	return s.documents(ctx, `SELECT old.schema::text FROM form_version cur
JOIN form_version old ON old.template_id = cur.template_id AND old.number < cur.number
WHERE cur.id = $1 ORDER BY old.number`, versionID)
}

// LatestAnswers は要件の提出ごとの、最新の改訂の中身を返す。
func (s *Store) LatestAnswers(ctx context.Context, requirementID uuid.UUID) ([]json.RawMessage, error) {
	return s.documents(ctx, `SELECT DISTINCT ON (rv.submission_id) rv.data::text FROM revision rv
JOIN submission s ON s.id = rv.submission_id
WHERE s.requirement_id = $1 ORDER BY rv.submission_id, rv.number DESC`, requirementID)
}

// documents は JSON を一列だけ返す問い合わせを読む。
func (s *Store) documents(ctx context.Context, sql string, args ...any) ([]json.RawMessage, error) {
	rows, err := s.q(ctx).Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (json.RawMessage, error) {
		var v string
		err := row.Scan(&v)
		return json.RawMessage(v), err
	})
}

// PinFormVersion は、要件の提出と改訂のうち、様式の版を持たない行に版を入れる。
func (s *Store) PinFormVersion(ctx context.Context, requirementID, versionID uuid.UUID) error {
	if _, err := s.q(ctx).Exec(ctx, `UPDATE submission SET form_version_id = $2 WHERE requirement_id = $1 AND form_version_id IS NULL`,
		requirementID, versionID); err != nil {
		return err
	}
	_, err := s.q(ctx).Exec(ctx, `UPDATE revision rv SET form_version_id = $2 FROM submission s
WHERE s.id = rv.submission_id AND s.requirement_id = $1 AND rv.form_version_id IS NULL`, requirementID, versionID)
	return err
}

// LockSubmissionsOf は要件の提出の全部を行ロックして、ID の順に返す。
func (s *Store) LockSubmissionsOf(ctx context.Context, requirementID uuid.UUID) ([]app.Submission, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+submissionCols+` FROM submission WHERE requirement_id = $1 ORDER BY id FOR UPDATE`, requirementID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.Submission, error) { return scanSubmission(row) })
}

// RepointDrafts は提出の様式の版だけを変える。
func (s *Store) RepointDrafts(ctx context.Context, ids []uuid.UUID, versionID uuid.UUID) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE submission SET form_version_id = $2 WHERE id = ANY ($1::uuid[])`, ids, versionID)
	return err
}

// RevisionRecipients は要件の対象者を返す。却下した参加の人には知らせない。
func (s *Store) RevisionRecipients(ctx context.Context, requirementID uuid.UUID) ([]app.Recipient, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT sb.respondent_person_id, sb.participation_id FROM submission sb
JOIN participation p ON p.id = sb.participation_id AND p.status <> 'rejected'
WHERE sb.requirement_id = $1 AND sb.respondent_person_id IS NOT NULL
UNION
SELECT m.person_id, sb.participation_id FROM submission sb
JOIN requirement r ON r.id = sb.requirement_id
JOIN participation p ON p.id = sb.participation_id AND p.status <> 'rejected'
JOIN membership m ON m.participation_id = sb.participation_id AND m.role = ANY (r.submitter_roles)
WHERE sb.requirement_id = $1 AND sb.respondent_person_id IS NULL
ORDER BY 1, 2`, requirementID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.Recipient, error) {
		var r app.Recipient
		err := row.Scan(&r.PersonID, &r.ParticipationID)
		return r, err
	})
}

// SubmissionRecipients は一つの提出を出せる人を返す（回答者ごとなら本人、参加の提出なら提出できる役割の人）。却下した参加の人には知らせない。
func (s *Store) SubmissionRecipients(ctx context.Context, submissionID uuid.UUID) ([]app.Recipient, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT DISTINCT coalesce(sb.respondent_person_id, m.person_id), sb.participation_id
FROM submission sb
JOIN requirement r ON r.id = sb.requirement_id
JOIN participation p ON p.id = sb.participation_id AND p.status <> 'rejected'
LEFT JOIN membership m ON sb.respondent_person_id IS NULL AND m.participation_id = sb.participation_id AND m.role = ANY (r.submitter_roles)
WHERE sb.id = $1 AND (sb.respondent_person_id IS NOT NULL OR m.person_id IS NOT NULL)
ORDER BY 1`, submissionID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.Recipient, error) {
		var r app.Recipient
		err := row.Scan(&r.PersonID, &r.ParticipationID)
		return r, err
	})
}
