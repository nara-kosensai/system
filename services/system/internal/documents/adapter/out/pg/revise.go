package pg

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/services/system/internal/documents/app"
	"github.com/fumikun/hr/services/system/internal/documents/domain"
)

// LockRequirement は要件を行ロックして返す。様式の行もロックする
// （同じ様式を使う別の要件と同時に編集しても、版の番号が重ならないように）。
func (s *Store) LockRequirement(ctx context.Context, id uuid.UUID) (app.Requirement, error) {
	// ロックと読み取りは分ける。結合したまま待つと、待っている間に版が差し替わった要件が見つからなくなる
	var template uuid.UUID
	err := s.q(ctx).QueryRow(ctx, `SELECT v.template_id FROM requirement r JOIN form_version v ON v.id = r.form_version_id WHERE r.id = $1`, id).Scan(&template)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Requirement{}, domain.ErrNotFound
	}
	if err != nil {
		return app.Requirement{}, err
	}
	if _, err := s.q(ctx).Exec(ctx, `SELECT 1 FROM form_template WHERE id = $1 FOR NO KEY UPDATE`, template); err != nil {
		return app.Requirement{}, err
	}
	if _, err := s.q(ctx).Exec(ctx, `SELECT 1 FROM requirement WHERE id = $1 FOR NO KEY UPDATE`, id); err != nil {
		return app.Requirement{}, err
	}
	return s.Requirement(ctx, id)
}

// VersionsOf は様式の版の全部を、番号の順に返す。
func (s *Store) VersionsOf(ctx context.Context, templateID uuid.UUID) ([]app.FormVersion, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, template_id, number, schema::text, ui_schema::text, published_at FROM form_version
WHERE template_id = $1 ORDER BY number`, templateID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.FormVersion, error) {
		var v app.FormVersion
		var schema, ui string
		err := row.Scan(&v.ID, &v.TemplateID, &v.Number, &schema, &ui, &v.PublishedAt)
		v.Schema, v.UISchema = json.RawMessage(schema), json.RawMessage(ui)
		return v, err
	})
}

// SaveRevised は公開した要件の属性と様式の版を書く。回答の単位・対象の役割・審査の始め方は変えない。
func (s *Store) SaveRevised(ctx context.Context, r app.Requirement) error {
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
  submitter_roles = $8, late_policy = $9, confirm_roles = $10, confirm_pledges = $11::jsonb, target_conditions = $12::jsonb
WHERE id = $1 AND status = 'published'`,
		r.ID, r.Name, r.FormVersionID, kinds, r.Required, r.OpensAt, r.DueAt,
		r.SubmitterRoles, r.LatePolicy, confirmRolesOf(r.ConfirmRoles), pledges, conds)
	return err
}
