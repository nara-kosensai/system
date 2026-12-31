package pg

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/notify/app"
)

// StageStore は app.StageStore の PostgreSQL 実装（審査プロセスの期限・12-FR-21）。
type StageStore struct{ R *tx.PgxRunner }

var _ app.StageStore = (*StageStore)(nil)

// NewStageStore は StageStore を作る。
func NewStageStore(r *tx.PgxRunner) *StageStore { return &StageStore{R: r} }

func (s *StageStore) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

// InTx は、ひとまとまりの処理をトランザクションにする。
func (s *StageStore) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return s.R.Run(ctx, fn)
}

// PendingStages は、今、審査中の段を返す（審査者と段の責任者を含む）。
// 段の開始時刻（stage_started_at）がない提出は含めない。
// 段の責任者は、担当教員の段なら参加の担当教員、ほかの段は年度の役割表の人（SPEC-11 11-FR-33）。
func (s *StageStore) PendingStages(ctx context.Context) ([]app.PendingStage, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT s.id, rs.position, r.name, s.stage_started_at, rs.deadline_business_days, rs.role, p.id, p.fiscal_year_id
FROM submission s
JOIN requirement r ON r.id = s.requirement_id
JOIN review_stage rs ON rs.requirement_id = s.requirement_id AND rs.position = s.current_stage
JOIN participation p ON p.id = s.participation_id
WHERE s.status = 'reviewing' AND s.respondent_person_id IS NULL AND s.stage_started_at IS NOT NULL
ORDER BY s.stage_started_at, s.id`)
	if err != nil {
		return nil, err
	}
	type row struct {
		st          app.PendingStage
		role        string
		participant uuid.UUID
		fiscalYear  uuid.UUID
	}
	var found []row
	for rows.Next() {
		var rw row
		if err := rows.Scan(&rw.st.SubmissionID, &rw.st.Position, &rw.st.RequirementName, &rw.st.StartedAt, &rw.st.BusinessDays, &rw.role, &rw.participant, &rw.fiscalYear); err != nil {
			rows.Close()
			return nil, err
		}
		found = append(found, rw)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]app.PendingStage, 0, len(found))
	for _, rw := range found {
		people, err := s.responsible(ctx, rw.role, rw.participant, rw.fiscalYear)
		if err != nil {
			return nil, err
		}
		rw.st.Recipients = people
		out = append(out, rw.st)
	}
	return out, nil
}

// responsible は、段の審査者と責任者の人の ID を返す。
func (s *StageStore) responsible(ctx context.Context, role string, participationID, fiscalYearID uuid.UUID) ([]uuid.UUID, error) {
	var query string
	var args []any
	if role == "supervising_teacher" {
		query = `SELECT person_id FROM participation_advisor WHERE participation_id = $1 ORDER BY person_id`
		args = []any{participationID}
	} else {
		query = `SELECT person_id FROM role_assignment WHERE fiscal_year_id = $1 AND role = $2 ORDER BY person_id`
		args = []any{fiscalYearID, role}
	}
	rows, err := s.q(ctx).Query(ctx, query, args...)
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

// ClaimStageAlert は段の超過の通知を一人に一度だけ書く。すでにあれば false。
func (s *StageStore) ClaimStageAlert(ctx context.Context, submissionID uuid.UUID, position int, personID uuid.UUID, at time.Time) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `INSERT INTO inbox_stage_alert_sent (submission_id, stage_position, person_id, sent_at)
VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, submissionID, position, personID, at)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}
