// Package pg は資料（SPEC-25）の保存先の PostgreSQL 実装。
package pg

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/materials/app"
	"github.com/fumikun/hr/services/system/internal/materials/domain"
)

// Store は app.Store の実装。
type Store struct{ R *tx.PgxRunner }

var _ app.Store = (*Store)(nil)

// NewStore は Store を作る。
func NewStore(r *tx.PgxRunner) *Store { return &Store{R: r} }

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

// InTx は、ひとまとまりの処理をトランザクションにする。
func (s *Store) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return s.R.Run(ctx, fn)
}

// 対象として数える参加（終わったもの・却下を除く。お知らせの宛先と同じ）と、代表者として扱う役割。
const (
	activeTarget    = `material_shown_to(m, p) AND p.status NOT IN ('rejected', 'ended', 'settled')`
	representatives = `('representative')`
)

const materialSelect = `SELECT m.id, m.fiscal_year_id, m.title, m.description, m.target_kinds, m.target_conditions, m.ask_confirm,
  m.current_version, v.created_at, f.id, f.name, f.kind, f.size, c.total, c.confirmed
FROM material m
JOIN material_version v ON v.material_id = m.id AND v.number = m.current_version
JOIN file_object f ON f.id = v.file_id
CROSS JOIN LATERAL (
  SELECT count(*)::int AS total, count(mc.participation_id)::int AS confirmed
  FROM participation p
  LEFT JOIN material_confirmation mc ON mc.material_id = m.id AND mc.version = m.current_version AND mc.participation_id = p.id
  WHERE ` + activeTarget + `
) c
WHERE m.deleted_at IS NULL`

func scanMaterial(r pgx.Row) (app.Material, error) {
	var m app.Material
	var conds []byte
	if err := r.Scan(&m.ID, &m.FiscalYearID, &m.Title, &m.Description, &m.Kinds, &conds, &m.AskConfirm,
		&m.Version, &m.UpdatedAt, &m.File.ID, &m.File.Name, &m.File.Kind, &m.File.Size, &m.TargetCount, &m.ConfirmedCount); err != nil {
		return app.Material{}, err
	}
	return m, json.Unmarshal(conds, &m.Conditions)
}

// collect は行を順に読む。
func collect[T any](rows pgx.Rows, err error, scan func(pgx.Row) (T, error)) ([]T, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// IsStaff は、その人がその年度の役割表に載っているか（お知らせと同じ。12-FR-31）。
func (s *Store) IsStaff(ctx context.Context, personID, fiscalYearID uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM role_assignment WHERE person_id = $1 AND fiscal_year_id = $2)`, personID, fiscalYearID).Scan(&ok)
	return ok, err
}

// OwnCleanFile は、owner が上げて検査を通った、暗号化されていないファイルか。
func (s *Store) OwnCleanFile(ctx context.Context, owner, file uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM file_object
WHERE id = $1 AND owner_id = $2 AND status = 'clean' AND deleted_at IS NULL AND NOT encrypted)`, file, owner).Scan(&ok)
	return ok, err
}

func conditionsJSON(cs []domain.Condition) (string, error) {
	if len(cs) == 0 {
		return "[]", nil
	}
	b, err := json.Marshal(cs)
	return string(b), err
}

// Insert は資料と最初の版を書く。
func (s *Store) Insert(ctx context.Context, m app.Material, by uuid.UUID) error {
	conds, err := conditionsJSON(m.Conditions)
	if err != nil {
		return err
	}
	if _, err := s.q(ctx).Exec(ctx, `INSERT INTO material (id, fiscal_year_id, title, description, target_kinds, target_conditions, ask_confirm, created_by, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8, $9, $9)`,
		m.ID, m.FiscalYearID, m.Title, m.Description, m.Kinds, conds, m.AskConfirm, by, m.UpdatedAt); err != nil {
		return err
	}
	return s.insertVersion(ctx, m.ID, 1, m.File.ID, by, m.UpdatedAt)
}

func (s *Store) insertVersion(ctx context.Context, id uuid.UUID, number int, file, by uuid.UUID, at time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO material_version (material_id, number, file_id, created_by, created_at) VALUES ($1, $2, $3, $4, $5)`,
		id, number, file, by, at)
	return err
}

// Get は消していない資料を返す。
func (s *Store) Get(ctx context.Context, id uuid.UUID) (app.Material, error) {
	m, err := scanMaterial(s.q(ctx).QueryRow(ctx, materialSelect+` AND m.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Material{}, domain.ErrNotFound
	}
	return m, err
}

// List は年度の資料を、新しく載せた順に返す。
func (s *Store) List(ctx context.Context, fiscalYearID uuid.UUID) ([]app.Material, error) {
	rows, err := s.q(ctx).Query(ctx, materialSelect+` AND m.fiscal_year_id = $1 ORDER BY v.created_at DESC, m.id`, fiscalYearID)
	return collect(rows, err, scanMaterial)
}

// Versions は版を新しい順に返す。
func (s *Store) Versions(ctx context.Context, id uuid.UUID) ([]app.Version, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT v.number, f.id, f.name, f.kind, f.size, pe.display_name, v.created_at
FROM material_version v JOIN file_object f ON f.id = v.file_id JOIN person pe ON pe.id = v.created_by
WHERE v.material_id = $1 ORDER BY v.number DESC`, id)
	return collect(rows, err, func(r pgx.Row) (app.Version, error) {
		var v app.Version
		return v, r.Scan(&v.Number, &v.File.ID, &v.File.Name, &v.File.Kind, &v.File.Size, &v.CreatedBy, &v.CreatedAt)
	})
}

// Organizations は対象の参加と、今の版の確認を返す。未確認が先。
func (s *Store) Organizations(ctx context.Context, id uuid.UUID) ([]app.Organization, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT p.id, p.name, o.name, mc.confirmed_at, coalesce(pe.display_name, '')
FROM material m JOIN participation p ON `+activeTarget+` JOIN organization o ON o.id = p.organization_id
LEFT JOIN material_confirmation mc ON mc.material_id = m.id AND mc.version = m.current_version AND mc.participation_id = p.id
LEFT JOIN person pe ON pe.id = mc.person_id
WHERE m.id = $1 ORDER BY mc.confirmed_at IS NOT NULL, p.name, p.id`, id)
	return collect(rows, err, func(r pgx.Row) (app.Organization, error) {
		var o app.Organization
		return o, r.Scan(&o.ParticipationID, &o.Name, &o.OrganizationName, &o.ConfirmedAt, &o.ConfirmedBy)
	})
}

// changed は、更新した行がなければ ErrNotFound にする。
func (s *Store) changed(ctx context.Context, sql string, args ...any) error {
	tag, err := s.q(ctx).Exec(ctx, sql, args...)
	if err == nil && tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return err
}

// UpdateContent は名前・説明・対象・確認の要否を書き直す。
func (s *Store) UpdateContent(ctx context.Context, id uuid.UUID, c domain.Content, at time.Time) error {
	conds, err := conditionsJSON(c.Conditions)
	if err != nil {
		return err
	}
	return s.changed(ctx, `UPDATE material SET title = $2, description = $3, target_kinds = $4, target_conditions = $5::jsonb, ask_confirm = $6, updated_at = $7
WHERE id = $1 AND deleted_at IS NULL`, id, c.Title, c.Description, c.Kinds, conds, c.AskConfirm, at)
}

// AddVersion は次の版を書く。番号は行のロックの中で決まるので、同時の差し替えでも重ならない。
func (s *Store) AddVersion(ctx context.Context, id, file, by uuid.UUID, at time.Time) (int, error) {
	var n int
	err := s.q(ctx).QueryRow(ctx, `UPDATE material SET current_version = current_version + 1, updated_at = $2
WHERE id = $1 AND deleted_at IS NULL RETURNING current_version`, id, at).Scan(&n)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, domain.ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	return n, s.insertVersion(ctx, id, n, file, by, at)
}

// Delete は消した印を付ける。
func (s *Store) Delete(ctx context.Context, id uuid.UUID, at time.Time) error {
	return s.changed(ctx, `UPDATE material SET deleted_at = $2, updated_at = $2 WHERE id = $1 AND deleted_at IS NULL`, id, at)
}

// ShownTo は参加から見える資料を返す。確認が要るものが先、あとは新しく載せた順。
func (s *Store) ShownTo(ctx context.Context, participationID uuid.UUID) ([]app.Shown, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT m.id, m.title, m.description, m.current_version, f.id, f.name, f.kind, f.size, v.created_at, m.ask_confirm, mc.confirmed_at
FROM participation p JOIN material m ON material_shown_to(m, p)
JOIN material_version v ON v.material_id = m.id AND v.number = m.current_version
JOIN file_object f ON f.id = v.file_id
LEFT JOIN material_confirmation mc ON mc.material_id = m.id AND mc.version = m.current_version AND mc.participation_id = p.id
WHERE p.id = $1 ORDER BY (m.ask_confirm AND mc.confirmed_at IS NULL) DESC, v.created_at DESC, m.id`, participationID)
	return collect(rows, err, func(r pgx.Row) (app.Shown, error) {
		var m app.Shown
		return m, r.Scan(&m.ID, &m.Title, &m.Description, &m.Version, &m.File.ID, &m.File.Name, &m.File.Kind, &m.File.Size, &m.UpdatedAt, &m.AskConfirm, &m.ConfirmedAt)
	})
}

// Confirm は今の版の確認を書く。差し替えと重ならないように、資料の行を共有ロックで取る。
func (s *Store) Confirm(ctx context.Context, participationID, id uuid.UUID, version int, by uuid.UUID, at time.Time) error {
	return s.R.Run(ctx, func(ctx context.Context) error {
		var current int
		var ask bool
		err := s.q(ctx).QueryRow(ctx, `SELECT m.current_version, m.ask_confirm FROM material m JOIN participation p ON p.id = $1 AND material_shown_to(m, p)
WHERE m.id = $2 FOR SHARE OF m`, participationID, id).Scan(&current, &ask)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		if !ask || current != version {
			return domain.ErrStale
		}
		_, err = s.q(ctx).Exec(ctx, `INSERT INTO material_confirmation (material_id, version, participation_id, person_id, confirmed_at)
VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`, id, version, participationID, by, at)
		return err
	})
}

// IsRepresentative は、その参加の代表者か。
func (s *Store) IsRepresentative(ctx context.Context, participationID, personID uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM membership WHERE participation_id = $1 AND person_id = $2 AND role IN `+representatives+`)`,
		participationID, personID).Scan(&ok)
	return ok, err
}

// Recipients は資料が見える参加の構成員（有効な人だけ）。
func (s *Store) Recipients(ctx context.Context, id uuid.UUID) ([]app.Recipient, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT mb.person_id, p.id, bool_or(mb.role IN `+representatives+`)
FROM material m JOIN participation p ON `+activeTarget+` JOIN membership mb ON mb.participation_id = p.id
JOIN person pe ON pe.id = mb.person_id AND pe.status = 'active'
WHERE m.id = $1 GROUP BY mb.person_id, p.id ORDER BY p.id, mb.person_id`, id)
	return collect(rows, err, func(r pgx.Row) (app.Recipient, error) {
		var x app.Recipient
		return x, r.Scan(&x.PersonID, &x.ParticipationID, &x.Representative)
	})
}

// CanReadFile は、人がその資料のファイルを読めるか。年度のスタッフは全部の版、対象の参加の構成員・担当教員は今の版だけ。
func (s *Store) CanReadFile(ctx context.Context, person, file uuid.UUID) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (
  SELECT 1 FROM material_version v JOIN material m ON m.id = v.material_id
  WHERE v.file_id = $2 AND (
    EXISTS (SELECT 1 FROM role_assignment ra WHERE ra.fiscal_year_id = m.fiscal_year_id AND ra.person_id = $1)
    OR EXISTS (SELECT 1 FROM staff_assignment sa WHERE sa.fiscal_year_id = m.fiscal_year_id AND sa.person_id = $1)
    OR (v.number = m.current_version AND EXISTS (
      SELECT 1 FROM participation p WHERE material_shown_to(m, p) AND (
        EXISTS (SELECT 1 FROM membership mb WHERE mb.participation_id = p.id AND mb.person_id = $1)
        OR EXISTS (SELECT 1 FROM participation_advisor a WHERE a.participation_id = p.id AND a.person_id = $1))))))`, person, file).Scan(&ok)
	return ok, err
}
