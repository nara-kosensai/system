package pg

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/documents/submission/app"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// Board は app.Board の PostgreSQL 実装（SPEC-13 の提出状況・一括操作）。
type Board struct{ R *tx.PgxRunner }

var _ app.Board = (*Board)(nil)

// NewBoard は Board を作る。
func NewBoard(r *tx.PgxRunner) *Board { return &Board{R: r} }

func (b *Board) q(ctx context.Context) tx.Querier { return b.R.Querier(ctx) }

// IsStaff は人が年度の役割表（審査の担当）に載っているかを返す。
// 部門に所属しているだけの実行委員（staff_assignment）は含めない（審査の画面を開けるのは審査の担当だけ。13-FR-30）。
func (b *Board) IsStaff(ctx context.Context, personID, fiscalYearID uuid.UUID) (bool, error) {
	var ok bool
	err := b.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM role_assignment WHERE fiscal_year_id = $1 AND person_id = $2)`, fiscalYearID, personID).Scan(&ok)
	return ok, err
}

// MatrixColumns は年度の公開済みの要件を、締切の順（締切なしは最後）・名前の順に返す。
func (b *Board) MatrixColumns(ctx context.Context, fiscalYearID uuid.UUID, f app.MatrixFilter) ([]app.MatrixRequirement, error) {
	rows, err := b.q(ctx).Query(ctx, `SELECT id, name, due_at, required, target_kinds, jsonb_array_length(target_conditions) > 0,
  ARRAY(SELECT role FROM review_stage WHERE requirement_id = requirement.id ORDER BY position)
FROM requirement
WHERE fiscal_year_id = $1 AND status = 'published'
  AND ($2::timestamptz IS NULL OR (due_at IS NOT NULL AND due_at <= $2))
ORDER BY due_at ASC NULLS LAST, name, id`, fiscalYearID, f.DueBefore)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.MatrixRequirement{}
	for rows.Next() {
		var c app.MatrixRequirement
		if err := rows.Scan(&c.ID, &c.Name, &c.DueAt, &c.Required, &c.TargetKinds, &c.Conditioned, &c.StageRoles); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ConditionMatches は年度の、対象の条件がある公開済みの要件について、その答えに合う参加の組を返す（11-FR-10）。
func (b *Board) ConditionMatches(ctx context.Context, fiscalYearID uuid.UUID) ([]app.ConditionMatch, error) {
	rows, err := b.q(ctx).Query(ctx, `SELECT r.id, p.id FROM requirement r
JOIN participation p ON p.fiscal_year_id = r.fiscal_year_id
WHERE r.fiscal_year_id = $1 AND r.status = 'published' AND jsonb_array_length(r.target_conditions) > 0
  AND extra_matches(p.extra, r.target_conditions)`, fiscalYearID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.ConditionMatch{}
	for rows.Next() {
		var m app.ConditionMatch
		if err := rows.Scan(&m.RequirementID, &m.ParticipationID); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// MatrixParticipations は年度の参加（却下を除く）を団体名・種類の順に返す。種類・所管・状態で絞る。
func (b *Board) MatrixParticipations(ctx context.Context, fiscalYearID uuid.UUID, f app.MatrixFilter) ([]app.MatrixParticipation, error) {
	rows, err := b.q(ctx).Query(ctx, `SELECT p.id, o.name, p.name, p.kind, p.status
FROM participation p JOIN organization o ON o.id = p.organization_id
WHERE p.fiscal_year_id = $1 AND p.status <> 'rejected'
  AND ($2 = '' OR p.kind = $2)
  AND ($3::uuid IS NULL OR p.owner_department_id = $3)
  AND ($4 = '' OR p.status = $4)
ORDER BY o.name, p.kind, p.id`, fiscalYearID, f.Kind, f.OwnerDepartmentID, f.ParticipationStatus)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.MatrixParticipation{}
	for rows.Next() {
		var p app.MatrixParticipation
		if err := rows.Scan(&p.ID, &p.OrganizationName, &p.Name, &p.Kind, &p.Status); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// stageJoin は提出の今の段の役割を付ける。段が 0 のときは 1 段目（StartReview と同じ決まり）。
const stageJoin = `LEFT JOIN review_stage st ON st.requirement_id = s.requirement_id AND st.position = GREATEST(s.current_stage, 1)`

// MatrixSubmissions は年度の提出の行を返す（集計の材料）。
func (b *Board) MatrixSubmissions(ctx context.Context, fiscalYearID uuid.UUID) ([]app.MatrixSubmission, error) {
	rows, err := b.q(ctx).Query(ctx, `SELECT s.id, s.participation_id, s.requirement_id, s.respondent_person_id, s.status, s.late, COALESCE(st.role, ''), x.due_at
FROM submission s
JOIN requirement r ON r.id = s.requirement_id
`+stageJoin+`
`+dueJoin+`
WHERE r.fiscal_year_id = $1`, fiscalYearID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.MatrixSubmission{}
	for rows.Next() {
		var v app.MatrixSubmission
		if err := rows.Scan(&v.ID, &v.ParticipationID, &v.RequirementID, &v.RespondentID, &v.Status, &v.Late, &v.StageRole, &v.ExtendedDueAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ReviewScope は人の審査の材料を、年度の中で一つの問い合わせで読む。
func (b *Board) ReviewScope(ctx context.Context, fiscalYearID, personID uuid.UUID) (app.ReviewScope, error) {
	rows, err := b.q(ctx).Query(ctx, `SELECT 'role', role, NULL::uuid FROM role_assignment WHERE fiscal_year_id = $1 AND person_id = $2
UNION ALL
SELECT 'teach', '', pt.participation_id FROM participation_advisor pt JOIN participation p ON p.id = pt.participation_id
WHERE p.fiscal_year_id = $1 AND pt.person_id = $2
UNION ALL
SELECT 'member', '', m.participation_id FROM membership m JOIN participation p ON p.id = m.participation_id
WHERE p.fiscal_year_id = $1 AND m.person_id = $2`, fiscalYearID, personID)
	if err != nil {
		return app.ReviewScope{}, err
	}
	defer rows.Close()
	sc := app.ReviewScope{Roles: map[string]bool{}, Teaching: map[uuid.UUID]bool{}, Member: map[uuid.UUID]bool{}}
	for rows.Next() {
		var kind, role string
		var part *uuid.UUID
		if err := rows.Scan(&kind, &role, &part); err != nil {
			return app.ReviewScope{}, err
		}
		switch {
		case kind == "role":
			sc.Roles[role] = true
		case kind == "teach" && part != nil:
			sc.Teaching[*part] = true
		case kind == "member" && part != nil:
			sc.Member[*part] = true
		}
	}
	return sc, rows.Err()
}

// RequirementSubmissions は要件の提出を、最新の改訂の中身つきで返す（要配慮の項目は改訂の中身に入らない）。
func (b *Board) RequirementSubmissions(ctx context.Context, requirementID uuid.UUID) ([]app.RequirementSubmission, error) {
	rows, err := b.q(ctx).Query(ctx, `SELECT s.id, s.participation_id, s.requirement_id, s.respondent_person_id, s.status, s.late, COALESCE(st.role, ''), x.due_at,
  o.name, p.name, rv.number, COALESCE(rv.data::text, '{}')
FROM submission s
JOIN participation p ON p.id = s.participation_id
JOIN organization o ON o.id = p.organization_id
JOIN requirement r ON r.id = s.requirement_id
`+stageJoin+`
`+dueJoin+`
LEFT JOIN LATERAL (SELECT number, data FROM revision WHERE submission_id = s.id ORDER BY number DESC LIMIT 1) rv ON true
WHERE s.requirement_id = $1
ORDER BY o.name, p.name, s.id`, requirementID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.RequirementSubmission{}
	for rows.Next() {
		var v app.RequirementSubmission
		var data string
		if err := rows.Scan(&v.ID, &v.ParticipationID, &v.RequirementID, &v.RespondentID, &v.Status, &v.Late, &v.StageRole, &v.ExtendedDueAt,
			&v.OrganizationName, &v.ParticipationName, &v.RevisionNumber, &data); err != nil {
			return nil, err
		}
		v.Data = json.RawMessage(data)
		out = append(out, v)
	}
	return out, rows.Err()
}

// CreateJob は一括操作のジョブを作る。
func (b *Board) CreateJob(ctx context.Context, job app.BulkJob) error {
	_, err := b.q(ctx).Exec(ctx, `INSERT INTO bulk_job (id, kind, params, requested_by, state, created_at)
VALUES ($1, $2, $3::jsonb, $4, $5, $6)`, job.ID, job.Kind, string(job.Params), job.RequestedBy, job.State, job.CreatedAt)
	return err
}

// FinishJob はジョブの状態と結果を書く。
func (b *Board) FinishJob(ctx context.Context, job app.BulkJob) error {
	_, err := b.q(ctx).Exec(ctx, `UPDATE bulk_job SET state = $2, result = $3::jsonb, finished_at = $4 WHERE id = $1`,
		job.ID, job.State, string(job.Result), job.FinishedAt)
	return err
}

// Job はジョブを一つ返す。なければ domain.ErrNotFound。
func (b *Board) Job(ctx context.Context, id uuid.UUID) (app.BulkJob, error) {
	var job app.BulkJob
	var params, result *string
	err := b.q(ctx).QueryRow(ctx, `SELECT id, kind, params::text, requested_by, state, result::text, created_at, finished_at
FROM bulk_job WHERE id = $1`, id).Scan(&job.ID, &job.Kind, &params, &job.RequestedBy, &job.State, &result, &job.CreatedAt, &job.FinishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.BulkJob{}, domain.ErrNotFound
	}
	if err != nil {
		return app.BulkJob{}, err
	}
	if params != nil {
		job.Params = json.RawMessage(*params)
	}
	if result != nil {
		job.Result = json.RawMessage(*result)
	}
	return job, nil
}
