package pg

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/services/system/internal/directory/app"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// SaveParticipationAttrs は参加の項目を書き、版を進める。版が違えば domain.ErrConflict（1つの文で比べる）。
func (s *Store) SaveParticipationAttrs(ctx context.Context, p *app.Participation, expectedVersion int, now time.Time) error {
	tag, err := s.q(ctx).Exec(ctx, `UPDATE participation SET name = $3, location = $4, owner_department_id = $5,
  customer_code = $6, extra = $7, version = version + 1, updated_at = $8
WHERE id = $1 AND version = $2`,
		p.ID, expectedVersion, p.Name, nullable(p.Location), p.OwnerDepartmentID, nullable(p.CustomerCode), jsonOrEmpty(p.Extra), now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrConflict
	}
	return nil
}

// ExtraSchema は年度・種類の追加項目の定義（項目と画面）。なければ domain.ErrNotFound
func (s *Store) ExtraSchema(ctx context.Context, yearID uuid.UUID, kind domain.Kind) (app.ExtraDefinition, error) {
	var def app.ExtraDefinition
	var schema, ui []byte
	err := s.q(ctx).QueryRow(ctx, `SELECT schema, ui_schema FROM participation_extra_schema WHERE fiscal_year_id = $1 AND kind = $2`,
		yearID, string(kind)).Scan(&schema, &ui)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.ExtraDefinition{}, domain.ErrNotFound
	}
	if err != nil {
		return app.ExtraDefinition{}, err
	}
	def.Schema, def.UISchema = schema, ui
	return def, nil
}

// SaveExtraSchema は年度・種類の追加項目の定義を書く（上書き）
func (s *Store) SaveExtraSchema(ctx context.Context, yearID uuid.UUID, kind domain.Kind, def app.ExtraDefinition, now time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO participation_extra_schema (fiscal_year_id, kind, schema, ui_schema, updated_at) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (fiscal_year_id, kind) DO UPDATE SET schema = EXCLUDED.schema, ui_schema = EXCLUDED.ui_schema, updated_at = EXCLUDED.updated_at`,
		yearID, string(kind), []byte(def.Schema), []byte(def.UISchema), now)
	return err
}
