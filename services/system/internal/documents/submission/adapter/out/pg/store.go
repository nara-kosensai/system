// Package pg は提出の PostgreSQL 実装（SPEC-11 11-FR-20〜26）。
package pg

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/documents/submission/app"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// Store は app.Store の PostgreSQL 実装。
type Store struct{ R *tx.PgxRunner }

var _ app.Store = (*Store)(nil)

// NewStore は Store を作る。
func NewStore(r *tx.PgxRunner) *Store { return &Store{R: r} }

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

// InTx は fn を一つのトランザクションで行う。
func (s *Store) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return s.R.Run(ctx, fn)
}

// Create は未着手の提出を作る。
func (s *Store) Create(ctx context.Context, v app.Submission) error {
	_, err := s.insert(ctx, v, "")
	return err
}

// InsertIfAbsent は未着手の提出を作る。同じ参加・要件・回答者の提出があれば作らず false を返す（一意の制約で判る）。
func (s *Store) InsertIfAbsent(ctx context.Context, v app.Submission) (bool, error) {
	tag, err := s.insert(ctx, v, " ON CONFLICT DO NOTHING")
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// insert は提出の行を作る。suffix は VALUES の後ろに付ける句（ON CONFLICT など）。
func (s *Store) insert(ctx context.Context, v app.Submission, suffix string) (pgconn.CommandTag, error) {
	draft, fileIDs, err := encodeDraft(v)
	if err != nil {
		return pgconn.CommandTag{}, err
	}
	return s.q(ctx).Exec(ctx, `INSERT INTO submission (id, participation_id, requirement_id, respondent_person_id, status, reason,
  current_stage, late, draft, draft_file_ids, version, submitted_at, decided_at, updated_at, stage_started_at, reviewer_draft,
  confirm_started_at, confirm_started_by, draft_updated_by, form_version_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, $10::jsonb, $11, $12, $13, $14, $15, $16::jsonb,
  $17, $18, $19, COALESCE($20::uuid, (SELECT r.form_version_id FROM requirement r WHERE r.id = $3)))`+suffix,
		v.ID, v.ParticipationID, v.RequirementID, v.RespondentID, v.Status, v.Reason,
		v.CurrentStage, v.Late, draft, fileIDs, v.Version, v.SubmittedAt, v.DecidedAt, v.UpdatedAt, v.StageStartedAt, reviewerDraft(v),
		v.ConfirmStartedAt, v.ConfirmStartedBy, v.DraftUpdatedBy, nilUUID(v.FormVersionID))
}

// PublishedTargets は参加に効く公開済みの要件を返す。却下された参加は空。
func (s *Store) PublishedTargets(ctx context.Context, participationID uuid.UUID) ([]app.Target, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT r.id, r.respondent_scope, r.respondent_roles FROM participation p
JOIN requirement r ON r.fiscal_year_id = p.fiscal_year_id
WHERE p.id = $1 AND p.status <> 'rejected' AND r.status = 'published'
  AND (cardinality(r.target_kinds) = 0 OR p.kind = ANY (r.target_kinds))
  AND extra_matches(p.extra, r.target_conditions)
ORDER BY r.id`, participationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.Target{}
	for rows.Next() {
		var t app.Target
		if err := rows.Scan(&t.RequirementID, &t.RespondentScope, &t.RespondentRoles); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// submissionCols は提出を読む列（scanSubmission と対で使う）。
const submissionCols = `id, participation_id, requirement_id, respondent_person_id, status, reason,
  current_stage, late, draft::text, draft_file_ids::text, version, submitted_at, decided_at, updated_at, stage_started_at, reviewer_draft::text,
  confirm_started_at, confirm_started_by, draft_updated_by,
  COALESCE(submission.form_version_id, (SELECT r.form_version_id FROM requirement r WHERE r.id = submission.requirement_id))`

// scanSubmission は submissionCols の一行を提出に読む。
func scanSubmission(row interface{ Scan(dest ...any) error }) (app.Submission, error) {
	var v app.Submission
	var draft, fileIDs, rdraft string
	err := row.Scan(&v.ID, &v.ParticipationID, &v.RequirementID, &v.RespondentID, &v.Status, &v.Reason,
		&v.CurrentStage, &v.Late, &draft, &fileIDs, &v.Version, &v.SubmittedAt, &v.DecidedAt, &v.UpdatedAt, &v.StageStartedAt, &rdraft,
		&v.ConfirmStartedAt, &v.ConfirmStartedBy, &v.DraftUpdatedBy, &v.FormVersionID)
	if err != nil {
		return app.Submission{}, err
	}
	v.Draft = json.RawMessage(draft)
	v.ReviewerDraft = json.RawMessage(rdraft)
	if err := json.Unmarshal([]byte(fileIDs), &v.DraftFileIDs); err != nil {
		return app.Submission{}, err
	}
	return v, nil
}

// Get は提出を一つ返す。
func (s *Store) Get(ctx context.Context, id uuid.UUID) (app.Submission, error) {
	v, err := scanSubmission(s.q(ctx).QueryRow(ctx, `SELECT `+submissionCols+` FROM submission WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Submission{}, domain.ErrNotFound
	}
	return v, err
}

// ListByParticipation は参加の提出を要件・ID の順に返す。
func (s *Store) ListByParticipation(ctx context.Context, participationID uuid.UUID) ([]app.Submission, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+submissionCols+` FROM submission WHERE participation_id = $1 ORDER BY requirement_id, id`, participationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.Submission{}
	for rows.Next() {
		v, err := scanSubmission(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SubmissionOfRevision は改訂が属する提出の ID を返す。
func (s *Store) SubmissionOfRevision(ctx context.Context, revisionID uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	err := s.q(ctx).QueryRow(ctx, `SELECT submission_id FROM revision WHERE id = $1`, revisionID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, domain.ErrNotFound
	}
	return id, err
}

// SubmissionsWithFile はファイルを下書きに添付している提出か、改訂に添付している提出の ID を返す。
func (s *Store) SubmissionsWithFile(ctx context.Context, fileID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT s.id FROM submission s
WHERE s.draft_file_ids ? ($1::text)
OR EXISTS (SELECT 1 FROM revision r WHERE r.submission_id = s.id AND r.file_ids ? ($1::text))
ORDER BY s.id`, fileID.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []uuid.UUID{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// SubmissionsOfFormVersion は、その版を使う提出（要件の今の版・下書きの版・改訂の版のどれか）の ID を返す。
func (s *Store) SubmissionsOfFormVersion(ctx context.Context, formVersionID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT s.id FROM submission s JOIN requirement r ON r.id = s.requirement_id
WHERE r.form_version_id = $1 OR s.form_version_id = $1
  OR EXISTS (SELECT 1 FROM revision rv WHERE rv.submission_id = s.id AND rv.form_version_id = $1)
ORDER BY s.id`, formVersionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []uuid.UUID{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// IsOwnerDeptOfRequirement は人が、今の年度で、要件の提出を持つ参加の所管部門のスタッフかを返す。
func (s *Store) IsOwnerDeptOfRequirement(ctx context.Context, requirementID, personID uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM submission sb
JOIN participation p ON p.id = sb.participation_id
JOIN fiscal_year fy ON fy.id = p.fiscal_year_id AND fy.is_current
JOIN staff_assignment sa ON sa.fiscal_year_id = fy.id AND sa.department_id = p.owner_department_id
WHERE sb.requirement_id = $1 AND sa.person_id = $2)`, requirementID, personID).Scan(&ok)
	return ok, err
}

// Update は提出を書き換える。保存されている版が expectedVersion と違えば domain.ErrConflict。
func (s *Store) Update(ctx context.Context, v app.Submission, expectedVersion int) error {
	draft, fileIDs, err := encodeDraft(v)
	if err != nil {
		return err
	}
	tag, err := s.q(ctx).Exec(ctx, `UPDATE submission SET status = $2, reason = $3, current_stage = $4, late = $5,
  draft = $6::jsonb, draft_file_ids = $7::jsonb, version = $8, submitted_at = $9, decided_at = $10, updated_at = $11, stage_started_at = $12, reviewer_draft = $14::jsonb,
  confirm_started_at = $15, confirm_started_by = $16, draft_updated_by = $17, form_version_id = COALESCE($18::uuid, form_version_id)
WHERE id = $1 AND version = $13`,
		v.ID, v.Status, v.Reason, v.CurrentStage, v.Late, draft, fileIDs, v.Version, v.SubmittedAt, v.DecidedAt, v.UpdatedAt, v.StageStartedAt, expectedVersion, reviewerDraft(v),
		v.ConfirmStartedAt, v.ConfirmStartedBy, v.DraftUpdatedBy, nilUUID(v.FormVersionID))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrConflict
	}
	return nil
}

// AddRevision は改訂を一つ足す。
func (s *Store) AddRevision(ctx context.Context, r app.Revision) error {
	fileIDs, err := json.Marshal(nonNilIDs(r.FileIDs))
	if err != nil {
		return err
	}
	_, err = s.q(ctx).Exec(ctx, `INSERT INTO revision (id, submission_id, number, data, file_ids, submitted_by, submitted_at, form_version_id)
VALUES ($1, $2, $3, $4::jsonb, $5::jsonb, $6, $7, COALESCE($8::uuid, (SELECT r.form_version_id FROM submission s JOIN requirement r ON r.id = s.requirement_id WHERE s.id = $2)))`,
		r.ID, r.SubmissionID, r.Number, string(r.Data), string(fileIDs), r.SubmittedBy, r.SubmittedAt, nilUUID(r.FormVersionID))
	return err
}

// Revisions は提出の改訂を番号の順に返す。
func (s *Store) Revisions(ctx context.Context, submissionID uuid.UUID) ([]app.Revision, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, submission_id, number, data::text, file_ids::text, submitted_by, submitted_at,
  COALESCE(revision.form_version_id, (SELECT r.form_version_id FROM submission s JOIN requirement r ON r.id = s.requirement_id WHERE s.id = revision.submission_id))
FROM revision WHERE submission_id = $1 ORDER BY number`, submissionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.Revision
	for rows.Next() {
		var r app.Revision
		var data, fileIDs string
		if err := rows.Scan(&r.ID, &r.SubmissionID, &r.Number, &data, &fileIDs, &r.SubmittedBy, &r.SubmittedAt, &r.FormVersionID); err != nil {
			return nil, err
		}
		r.Data = json.RawMessage(data)
		if err := json.Unmarshal([]byte(fileIDs), &r.FileIDs); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Rules は要件の設定と、固定された様式の版の定義を返す。
func (s *Store) Rules(ctx context.Context, requirementID uuid.UUID) (app.Rules, error) {
	var r app.Rules
	var schema, ui, pledges, conds string
	err := s.q(ctx).QueryRow(ctx, `SELECT r.id, r.status = 'published', v.schema::text, v.ui_schema::text, r.due_at, r.late_policy, r.resubmit_from_returned_stage, r.fiscal_year_id, r.target_kinds, r.respondent_scope,
  r.submitter_roles, r.respondent_roles,
  r.name, r.required, v.id, t.kind, r.confirm_roles, r.confirm_pledges::text, r.target_conditions::text
FROM requirement r JOIN form_version v ON v.id = r.form_version_id JOIN form_template t ON t.id = v.template_id WHERE r.id = $1`, requirementID).
		Scan(&r.RequirementID, &r.Published, &schema, &ui, &r.DueAt, &r.LatePolicy, &r.ResubmitFromReturned, &r.FiscalYearID, &r.TargetKinds, &r.RespondentScope,
			&r.SubmitterRoles, &r.RespondentRoles, &r.Name, &r.Required, &r.FormVersionID, &r.FormKind, &r.ConfirmRoles, &pledges, &conds)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Rules{}, domain.ErrNotFound
	}
	if err != nil {
		return app.Rules{}, err
	}
	if err := json.Unmarshal([]byte(conds), &r.TargetConditions); err != nil {
		return app.Rules{}, err
	}
	if err := json.Unmarshal([]byte(pledges), &r.ConfirmPledges); err != nil {
		return app.Rules{}, err
	}
	r.Schema = json.RawMessage(schema)
	r.UISchema = json.RawMessage(ui)
	return r, nil
}

// encodeDraft は下書きとファイルの ID を jsonb にする（nil は空の配列）。
func encodeDraft(v app.Submission) (string, string, error) {
	draft := string(v.Draft)
	if draft == "" {
		draft = "{}"
	}
	fileIDs, err := json.Marshal(nonNilIDs(v.DraftFileIDs))
	return draft, string(fileIDs), err
}

func nonNilIDs(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}

// Stages は要件の審査プロセスを順番に返す。
func (s *Store) Stages(ctx context.Context, requirementID uuid.UUID) ([]app.Stage, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT st.position, st.role, rr.name, st.pass_rule, st.deadline_business_days
FROM review_stage st JOIN reviewer_role rr ON rr.key = st.role WHERE st.requirement_id = $1 ORDER BY st.position`, requirementID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.Stage
	for rows.Next() {
		var st app.Stage
		if err := rows.Scan(&st.Position, &st.Role, &st.RoleName, &st.PassRule, &st.DeadlineBusinessDays); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// AddReview は判断を一つ足す。
func (s *Store) AddReview(ctx context.Context, r app.Review) error {
	data := string(r.ReviewerData)
	if data == "" {
		data = "{}"
	}
	reasonSegs, err := encodeSegments(r.ReasonSegments)
	if err != nil {
		return err
	}
	_, err = s.q(ctx).Exec(ctx, `INSERT INTO review (id, revision_id, stage_ord, reviewer_id, decision, reason, at, reviewer_data, reason_segments)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9::jsonb)`, r.ID, r.RevisionID, r.StageOrd, r.ReviewerID, r.Decision, r.Reason, r.At, data, reasonSegs)
	return err
}

// Approvers は改訂の段の承認者を返す。
func (s *Store) Approvers(ctx context.Context, revisionID uuid.UUID, stageOrd int) ([]uuid.UUID, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT reviewer_id FROM review WHERE revision_id = $1 AND stage_ord = $2 AND decision = 'approve'`, revisionID, stageOrd)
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

// reviewerDraft は審査者だけが書く項目の下書きを jsonb の文字列にする（空は {}）。
func reviewerDraft(v app.Submission) string {
	if len(v.ReviewerDraft) == 0 {
		return "{}"
	}
	return string(v.ReviewerDraft)
}

// Responses は要件の提出を、参加の種類・回答の有無で絞って返す（11-FR-76）。
// 中身は承認済みの提出の最新の改訂だけ。回答者の名前は返すが、見せるかは呼ぶ側で決める（11-FR-77）。
func (s *Store) Responses(ctx context.Context, requirementID uuid.UUID, f app.ResponseFilter) ([]app.Response, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT sb.status, sb.submitted_at, o.name, p.name, p.kind, COALESCE(pe.display_name, ''),
  CASE WHEN sb.status = 'approved' THEN rv.data::text END
FROM submission sb
JOIN participation p ON p.id = sb.participation_id
JOIN organization o ON o.id = p.organization_id
LEFT JOIN person pe ON pe.id = sb.respondent_person_id
LEFT JOIN LATERAL (SELECT data FROM revision WHERE submission_id = sb.id ORDER BY number DESC LIMIT 1) rv ON true
WHERE sb.requirement_id = $1
  AND ($2::text = '' OR p.kind = $2::text)
  AND ($3::boolean IS NULL OR (sb.status = 'approved') = $3::boolean)
  AND ($4::text = '' OR p.owner_department_id::text = $4::text)
ORDER BY sb.submitted_at NULLS LAST, sb.id`, requirementID, f.ParticipationKind, f.Answered, f.OwnerDepartmentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.Response
	for rows.Next() {
		var r app.Response
		var data *string
		if err := rows.Scan(&r.Status, &r.SubmittedAt, &r.OrganizationName, &r.ParticipationName, &r.ParticipationKind, &r.RespondentName, &data); err != nil {
			return nil, err
		}
		if data != nil {
			r.Data = json.RawMessage(*data)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PendingRevoke は改訂の承認の取り消しの依頼（一人目）を返す。なければ false（11-FR-25）。
func (s *Store) PendingRevoke(ctx context.Context, revisionID uuid.UUID) (app.Review, bool, error) {
	var r app.Review
	err := s.q(ctx).QueryRow(ctx, `SELECT id, revision_id, stage_ord, reviewer_id, decision, COALESCE(reason, ''), at
FROM review WHERE revision_id = $1 AND decision = 'revoke' ORDER BY at DESC LIMIT 1`, revisionID).
		Scan(&r.ID, &r.RevisionID, &r.StageOrd, &r.ReviewerID, &r.Decision, &r.Reason, &r.At)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Review{}, false, nil
	}
	if err != nil {
		return app.Review{}, false, err
	}
	return r, true, nil
}

// PendingRequired は参加の、まだ出展可を妨げる必要な要件の ID を返す（10-FR-31）。
// 要件が公開済みで必須、同じ年度で対象の種類が合うもののうち、提出がないか、承認されていない提出があるもの。
func (s *Store) PendingRequired(ctx context.Context, participationID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT r.id FROM participation p
JOIN requirement r ON r.fiscal_year_id = p.fiscal_year_id
WHERE p.id = $1 AND r.status = 'published' AND r.required
  AND (cardinality(r.target_kinds) = 0 OR p.kind = ANY (r.target_kinds))
  AND extra_matches(p.extra, r.target_conditions)
  AND (NOT EXISTS (SELECT 1 FROM submission s WHERE s.participation_id = p.id AND s.requirement_id = r.id)
    OR EXISTS (SELECT 1 FROM submission s WHERE s.participation_id = p.id AND s.requirement_id = r.id AND s.status <> 'approved'))
ORDER BY r.id`, participationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []uuid.UUID{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// nilUUID は空の ID を NULL にする（既定の版を使うときの引数）。
func nilUUID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}
