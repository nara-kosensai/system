// Package pg は書類の様式の PostgreSQL 実装。
package pg

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/documents/app"
	"github.com/fumikun/hr/services/system/internal/documents/domain"
)

// Store は app.Store の PostgreSQL 実装。
type Store struct{ R *tx.PgxRunner }

var _ app.Store = (*Store)(nil)

// NewStore は Store を作る。
func NewStore(r *tx.PgxRunner) *Store { return &Store{R: r} }

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

// CreateForm は様式と、その最初の版を一つのトランザクションで作る。
func (s *Store) CreateForm(ctx context.Context, t app.Template, v app.FormVersion) error {
	return s.R.Run(ctx, func(ctx context.Context) error {
		kind := t.Kind
		if kind == "" {
			kind = "form" // 型を省けば入力フォーム型（11-FR-01）
		}
		if _, err := s.q(ctx).Exec(ctx, `INSERT INTO form_template (id, name, kind, created_at) VALUES ($1, $2, $3, $4)`, t.ID, t.Name, kind, t.CreatedAt); err != nil {
			return err
		}
		return s.InsertVersion(ctx, v)
	})
}

// Version は版を一つ返す。
func (s *Store) Version(ctx context.Context, id uuid.UUID) (app.FormVersion, error) {
	var v app.FormVersion
	var schema string
	var ui string
	err := s.q(ctx).QueryRow(ctx, `SELECT id, template_id, number, schema::text, ui_schema::text, published_at FROM form_version WHERE id = $1`, id).
		Scan(&v.ID, &v.TemplateID, &v.Number, &schema, &ui, &v.PublishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.FormVersion{}, domain.ErrNotFound
	}
	v.Schema = json.RawMessage(schema)
	v.UISchema = json.RawMessage(ui)
	return v, err
}

// SetUISchema は下書きの UI Schema を書く。
func (s *Store) SetUISchema(ctx context.Context, id uuid.UUID, ui json.RawMessage) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE form_version SET ui_schema = $2::jsonb WHERE id = $1`, id, string(ui))
	return err
}

// SetSchema は下書きの定義を書く。
func (s *Store) SetSchema(ctx context.Context, id uuid.UUID, schema json.RawMessage) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE form_version SET schema = $2::jsonb WHERE id = $1`, id, string(schema))
	return err
}

// Publish は版を公開する。
func (s *Store) Publish(ctx context.Context, id uuid.UUID, at time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE form_version SET published_at = $2 WHERE id = $1`, id, at)
	return err
}

// Latest は様式の最新の版を返す。
func (s *Store) Latest(ctx context.Context, templateID uuid.UUID) (app.FormVersion, error) {
	var v app.FormVersion
	var schema, ui string
	err := s.q(ctx).QueryRow(ctx, `SELECT id, template_id, number, schema::text, ui_schema::text, published_at FROM form_version
WHERE template_id = $1 ORDER BY number DESC LIMIT 1`, templateID).
		Scan(&v.ID, &v.TemplateID, &v.Number, &schema, &ui, &v.PublishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.FormVersion{}, domain.ErrNotFound
	}
	v.Schema = json.RawMessage(schema)
	v.UISchema = json.RawMessage(ui)
	return v, err
}

// InsertVersion は版を一つ足す。
func (s *Store) InsertVersion(ctx context.Context, v app.FormVersion) error {
	ui := string(v.UISchema)
	if ui == "" {
		ui = "{}"
	}
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO form_version (id, template_id, number, schema, ui_schema, published_at) VALUES ($1, $2, $3, $4::jsonb, $5::jsonb, $6)`,
		v.ID, v.TemplateID, v.Number, string(v.Schema), ui, v.PublishedAt)
	return err
}

// CreateRequirement は要件を作る。
func (s *Store) CreateRequirement(ctx context.Context, r app.Requirement) error {
	kinds := r.TargetKinds
	if kinds == nil {
		kinds = []string{}
	}
	// 空の設定は既定にする（domain の既定と同じ。直接作る呼び出しでも制約に当たらないように）
	roles := r.SubmitterRoles
	if len(roles) == 0 {
		roles = domain.DefaultSubmitterRoles
	}
	late, scope := r.LatePolicy, r.RespondentScope
	if late == "" {
		late = "reject"
	}
	if scope == "" {
		scope = "participation"
	}
	pledges, err := pledgesJSON(r.ConfirmPledges)
	if err != nil {
		return err
	}
	conds, err := targetConditionsJSON(r.TargetConditions)
	if err != nil {
		return err
	}
	_, err = s.q(ctx).Exec(ctx, `INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, target_kinds, required, opens_at, due_at, status, created_at,
  submitter_roles, late_policy, resubmit_from_returned_stage, respondent_scope, respondent_roles, confirm_roles, confirm_pledges, target_conditions)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17::jsonb, $18::jsonb)`,
		r.ID, r.FiscalYearID, r.Name, r.FormVersionID, kinds, r.Required, r.OpensAt, r.DueAt, r.Status, r.CreatedAt,
		roles, late, r.ResubmitFromReturnedStage, scope, r.RespondentRoles, confirmRolesOf(r.ConfirmRoles), pledges, conds)
	return err
}

// requirementCols は要件の読み取りの列（様式の名前と版の番号を、結合して入れる）。
const requirementCols = `SELECT r.id, r.fiscal_year_id, r.name, r.form_version_id, r.target_kinds, r.required, r.opens_at, r.due_at, r.status, r.created_at,
  r.submitter_roles, r.late_policy, r.resubmit_from_returned_stage, r.respondent_scope,
  t.name, v.number, r.respondent_roles, r.confirm_roles, r.confirm_pledges::text, r.target_conditions::text
FROM requirement r
JOIN form_version v ON v.id = r.form_version_id
JOIN form_template t ON t.id = v.template_id`

// scanRequirement は requirementCols の一行を要件にする。
func scanRequirement(row pgx.Row) (app.Requirement, error) {
	var r app.Requirement
	var pledges, conds string
	if err := row.Scan(&r.ID, &r.FiscalYearID, &r.Name, &r.FormVersionID, &r.TargetKinds, &r.Required, &r.OpensAt, &r.DueAt, &r.Status, &r.CreatedAt,
		&r.SubmitterRoles, &r.LatePolicy, &r.ResubmitFromReturnedStage, &r.RespondentScope,
		&r.FormName, &r.FormNumber, &r.RespondentRoles, &r.ConfirmRoles, &pledges, &conds); err != nil {
		return app.Requirement{}, err
	}
	if err := json.Unmarshal([]byte(pledges), &r.ConfirmPledges); err != nil {
		return app.Requirement{}, err
	}
	if err := json.Unmarshal([]byte(conds), &r.TargetConditions); err != nil {
		return app.Requirement{}, err
	}
	return r, nil
}

// Requirement は要件を一つ返す。
func (s *Store) Requirement(ctx context.Context, id uuid.UUID) (app.Requirement, error) {
	r, err := scanRequirement(s.q(ctx).QueryRow(ctx, requirementCols+` WHERE r.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Requirement{}, domain.ErrNotFound
	}
	return r, err
}

// Requirements は年度の要件を作った順に返す。
func (s *Store) Requirements(ctx context.Context, fiscalYearID uuid.UUID) ([]app.Requirement, error) {
	rows, err := s.q(ctx).Query(ctx, requirementCols+` WHERE r.fiscal_year_id = $1 ORDER BY r.created_at, r.id`, fiscalYearID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.Requirement
	for rows.Next() {
		r, err := scanRequirement(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// UpdateRequirement は下書きの要件の属性を書く。
func (s *Store) UpdateRequirement(ctx context.Context, r app.Requirement) error {
	kinds := r.TargetKinds
	if kinds == nil {
		kinds = []string{}
	}
	pledges, err := pledgesJSON(r.ConfirmPledges)
	if err != nil {
		return err
	}
	conds, err := targetConditionsJSON(r.TargetConditions)
	if err != nil {
		return err
	}
	_, err = s.q(ctx).Exec(ctx, `UPDATE requirement SET name = $2, form_version_id = $3, target_kinds = $4, required = $5, opens_at = $6, due_at = $7,
  submitter_roles = $8, late_policy = $9, resubmit_from_returned_stage = $10, respondent_scope = $11,
  respondent_roles = $12, confirm_roles = $13, confirm_pledges = $14::jsonb, target_conditions = $15::jsonb
WHERE id = $1 AND status = 'draft'`,
		r.ID, r.Name, r.FormVersionID, kinds, r.Required, r.OpensAt, r.DueAt,
		r.SubmitterRoles, r.LatePolicy, r.ResubmitFromReturnedStage, r.RespondentScope, r.RespondentRoles, confirmRolesOf(r.ConfirmRoles), pledges, conds)
	return err
}

// Templates は様式の一覧を作った順に返し、版を番号の順に付ける。
func (s *Store) Templates(ctx context.Context) ([]app.TemplateWithVersions, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT t.id, t.name, t.kind, t.created_at, v.id, v.template_id, v.number, v.schema::text, v.ui_schema::text, v.published_at
FROM form_template t JOIN form_version v ON v.template_id = t.id
ORDER BY t.created_at DESC, t.id, v.number`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.TemplateWithVersions
	index := map[uuid.UUID]int{}
	for rows.Next() {
		var t app.Template
		var v app.FormVersion
		var schema, ui string
		if err := rows.Scan(&t.ID, &t.Name, &t.Kind, &t.CreatedAt, &v.ID, &v.TemplateID, &v.Number, &schema, &ui, &v.PublishedAt); err != nil {
			return nil, err
		}
		v.Schema = json.RawMessage(schema)
		v.UISchema = json.RawMessage(ui)
		i, ok := index[t.ID]
		if !ok {
			i = len(out)
			index[t.ID] = i
			out = append(out, app.TemplateWithVersions{Template: t})
		}
		out[i].Versions = append(out[i].Versions, v)
	}
	return out, rows.Err()
}

// PublishRequirement は要件を公開済みにする。
func (s *Store) PublishRequirement(ctx context.Context, id uuid.UUID) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE requirement SET status = 'published' WHERE id = $1`, id)
	return err
}

// AddStage は審査プロセスを一つ足す。
// 担当（審査の担当の key）は外部キーで確かめる。存在しなければ domain.ErrStageInvalid。
func (s *Store) AddStage(ctx context.Context, st app.Stage) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO review_stage (requirement_id, position, role, pass_rule, deadline_business_days) VALUES ($1, $2, $3, $4, $5)`,
		st.RequirementID, st.Position, st.Role, st.PassRule, st.DeadlineBusinessDays)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" {
		return domain.ErrStageInvalid
	}
	return err
}

// DeleteStages は要件の審査プロセスを全部消す。
func (s *Store) DeleteStages(ctx context.Context, requirementID uuid.UUID) error {
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM review_stage WHERE requirement_id = $1`, requirementID)
	return err
}

// Stages は要件の審査プロセスを順番に返す。
func (s *Store) Stages(ctx context.Context, requirementID uuid.UUID) ([]app.Stage, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT requirement_id, position, role, pass_rule, deadline_business_days FROM review_stage
WHERE requirement_id = $1 ORDER BY position`, requirementID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.Stage
	for rows.Next() {
		var st app.Stage
		if err := rows.Scan(&st.RequirementID, &st.Position, &st.Role, &st.PassRule, &st.DeadlineBusinessDays); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// FiscalYearExists は年度があるかを返す。
func (s *Store) FiscalYearExists(ctx context.Context, id uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM fiscal_year WHERE id = $1)`, id).Scan(&ok)
	return ok, err
}

// InTx は fn を一つのトランザクションで行う。
func (s *Store) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return s.R.Run(ctx, fn)
}

// targetConditionsJSON は対象の条件の JSON（空は '[]'。NULL にしない）。
func targetConditionsJSON(cs []domain.TargetCondition) (string, error) {
	if cs == nil {
		cs = []domain.TargetCondition{}
	}
	b, err := json.Marshal(cs)
	return string(b), err
}

// pledgesJSON は確認の宣誓を jsonb の配列にする（nil は空の配列）。
func pledgesJSON(ps []domain.ConfirmPledge) (string, error) {
	if ps == nil {
		ps = []domain.ConfirmPledge{}
	}
	b, err := json.Marshal(ps)
	return string(b), err
}

// confirmRolesOf は確認の役割を、NULL にしない配列にする（既定は空。制約は {} を許す）。
func confirmRolesOf(roles []string) []string {
	if roles == nil {
		return []string{}
	}
	return roles
}
