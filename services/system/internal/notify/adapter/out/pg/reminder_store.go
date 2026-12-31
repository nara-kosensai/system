package pg

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/notify/app"
)

// ReminderStore は app.ReminderStore の PostgreSQL 実装。
type ReminderStore struct{ R *tx.PgxRunner }

var _ app.ReminderStore = (*ReminderStore)(nil)

// NewReminderStore は ReminderStore を作る。
func NewReminderStore(r *tx.PgxRunner) *ReminderStore { return &ReminderStore{R: r} }

func (s *ReminderStore) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

// InTx は、ひとまとまりの処理をトランザクションにする。
func (s *ReminderStore) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return s.R.Run(ctx, fn)
}

// dueJoin は参加の締切の延長（x）を付ける。元の締切より後のときだけ効く（11-FR-87。documents/submission の dueJoin と同じ条件）。
const dueJoin = `LEFT JOIN requirement_due_extension x ON x.requirement_id = r.id AND x.participation_id = p.id AND x.due_at > r.due_at`

// DeadlinesBetween は、締切が [from, to) にある公開済みの必須の要件と、その対象の参加の代表者を返す。
// 対象は要件の種類（target_kinds。空なら全部）・対象の条件（target_conditions）と年度で決まる。終わった・止まった参加は除く。
func (s *ReminderStore) DeadlinesBetween(ctx context.Context, from, to time.Time) ([]app.Deadline, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT r.id, r.name, ft.name, o.name, p.id, m.person_id, COALESCE(x.due_at, r.due_at) AS due
FROM requirement r
JOIN form_version fv ON fv.id = r.form_version_id
JOIN form_template ft ON ft.id = fv.template_id
JOIN participation p ON p.fiscal_year_id = r.fiscal_year_id
  AND (cardinality(r.target_kinds) = 0 OR p.kind = ANY (r.target_kinds))
  AND extra_matches(p.extra, r.target_conditions)
  AND p.status NOT IN ('rejected', 'suspended', 'ended', 'settled')
JOIN organization o ON o.id = p.organization_id
JOIN membership m ON m.participation_id = p.id AND m.role = 'representative'
`+dueJoin+`
WHERE r.status = 'published' AND r.required
  AND COALESCE(x.due_at, r.due_at) >= $1 AND COALESCE(x.due_at, r.due_at) < $2
ORDER BY due, r.id, p.id, m.person_id`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.Deadline
	for rows.Next() {
		var d app.Deadline
		if err := rows.Scan(&d.RequirementID, &d.RequirementName, &d.FormName, &d.OrganizationName, &d.ParticipationID, &d.PersonID, &d.DueAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// RespondentDeadlinesBetween は、締切が [from, to) にある構成員ごとのアンケートのうち、まだ未回答の人を返す（AC §8.7）。
// 未回答は、未着手・下書き・差し戻し（回答を直せるうちは、締切まで督促の対象）。
func (s *ReminderStore) RespondentDeadlinesBetween(ctx context.Context, from, to time.Time) ([]app.Deadline, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT r.id, r.name, ft.name, o.name, p.id, sb.respondent_person_id, COALESCE(x.due_at, r.due_at) AS due
FROM submission sb
JOIN requirement r ON r.id = sb.requirement_id
JOIN form_version fv ON fv.id = r.form_version_id
JOIN form_template ft ON ft.id = fv.template_id
JOIN participation p ON p.id = sb.participation_id
JOIN organization o ON o.id = p.organization_id
`+dueJoin+`
WHERE r.status = 'published' AND r.respondent_scope = 'member' AND sb.respondent_person_id IS NOT NULL
  AND sb.status IN ('not_started', 'draft', 'returned')
  AND COALESCE(x.due_at, r.due_at) >= $1 AND COALESCE(x.due_at, r.due_at) < $2
  AND p.status NOT IN ('rejected', 'suspended', 'ended', 'settled')
ORDER BY due, r.id, p.id, sb.respondent_person_id`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.Deadline
	for rows.Next() {
		var d app.Deadline
		if err := rows.Scan(&d.RequirementID, &d.RequirementName, &d.FormName, &d.OrganizationName, &d.ParticipationID, &d.PersonID, &d.DueAt); err != nil {
			return nil, err
		}
		d.Respondent = true
		out = append(out, d)
	}
	return out, rows.Err()
}

// Submitted は、その参加がその要件をもう提出しているか（SPEC-11 の提出の表 submission）。
// 未着手・下書き・差し戻しは未提出（差し戻しは団体が直して出し直す必要があるので、督促を送る）。
// 提出後（審査中・承認・却下）は提出済み。
func (s *ReminderStore) Submitted(ctx context.Context, participationID, requirementID uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM submission
WHERE participation_id = $1 AND requirement_id = $2 AND respondent_person_id IS NULL
  AND status NOT IN ('not_started', 'draft', 'returned'))`, participationID, requirementID).Scan(&ok)
	return ok, err
}

// ClaimReminder は督促の記録を書く。同じ督促が記録済みなら false。
func (s *ReminderStore) ClaimReminder(ctx context.Context, requirementID, participationID, personID uuid.UUID, kind string, at time.Time) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `INSERT INTO inbox_reminder_sent (requirement_id, participation_id, person_id, kind, sent_at)
VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`, requirementID, participationID, personID, kind, at)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// ResetReminders は参加の督促の記録を消し、前の締切で入れた「やること」を終わらせる（締切が変わったとき。11-FR-87）。
func (s *ReminderStore) ResetReminders(ctx context.Context, requirementID, participationID uuid.UUID, at time.Time) error {
	return s.InTx(ctx, func(ctx context.Context) error {
		if _, err := s.q(ctx).Exec(ctx, `UPDATE inbox_item SET done_at = $3
WHERE source = 'documents' AND kind = 'todo' AND done_at IS NULL AND link = $4
  AND person_id IN (SELECT person_id FROM inbox_reminder_sent WHERE requirement_id = $1 AND participation_id = $2)`,
			requirementID, participationID, at, app.ReminderLink(requirementID, participationID)); err != nil {
			return err
		}
		_, err := s.q(ctx).Exec(ctx, `DELETE FROM inbox_reminder_sent WHERE requirement_id = $1 AND participation_id = $2`, requirementID, participationID)
		return err
	})
}
