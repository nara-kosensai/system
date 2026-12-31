package pg

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/documents/submission/app"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// Exports は app.ExportStore の PostgreSQL 実装（SPEC-13 の出力と、出力に使う材料）。
type Exports struct{ R *tx.PgxRunner }

var _ app.ExportStore = (*Exports)(nil)

// NewExports は Exports を作る。
func NewExports(r *tx.PgxRunner) *Exports { return &Exports{R: r} }

func (x *Exports) q(ctx context.Context) tx.Querier { return x.R.Querier(ctx) }

// CreateExport は出力の依頼を作る。
func (x *Exports) CreateExport(ctx context.Context, e app.Export) error {
	params, err := json.Marshal(e.Params)
	if err != nil {
		return err
	}
	_, err = x.q(ctx).Exec(ctx, `INSERT INTO export_file (id, person_id, kind, params, state, created_at, expires_at)
VALUES ($1, $2, $3, $4::jsonb, $5, $6, $7)`, e.ID, e.PersonID, e.Kind, string(params), e.State, e.CreatedAt, e.ExpiresAt)
	return err
}

// Export は出力を一つ返す。中身は withData のときだけ読む。
func (x *Exports) Export(ctx context.Context, id uuid.UUID, withData bool) (app.Export, error) {
	data := `NULL::bytea`
	if withData {
		data = `data`
	}
	var e app.Export
	var params, errText, name, ctype string
	err := x.q(ctx).QueryRow(ctx, `SELECT id, person_id, kind, params::text, state, error, name, content_type, `+data+`, created_at, finished_at, expires_at, downloaded_at
FROM export_file WHERE id = $1`, id).Scan(&e.ID, &e.PersonID, &e.Kind, &params, &e.State, &errText, &name, &ctype, &e.Data,
		&e.CreatedAt, &e.FinishedAt, &e.ExpiresAt, &e.DownloadedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Export{}, domain.ErrNotFound
	}
	if err != nil {
		return app.Export{}, err
	}
	e.Error, e.Name, e.ContentType = errText, name, ctype
	if err := json.Unmarshal([]byte(params), &e.Params); err != nil {
		return app.Export{}, err
	}
	return e, nil
}

// ClaimExport は待ちの一件を running にして返す。同時に複数のワーカーが取らないように SKIP LOCKED を使う。
func (x *Exports) ClaimExport(ctx context.Context) (app.Export, bool, error) {
	var e app.Export
	var params string
	err := x.q(ctx).QueryRow(ctx, `UPDATE export_file SET state = 'running'
WHERE id = (SELECT id FROM export_file WHERE state = 'queued' ORDER BY created_at, id FOR UPDATE SKIP LOCKED LIMIT 1)
RETURNING id, person_id, kind, params::text, state, created_at, expires_at`).Scan(&e.ID, &e.PersonID, &e.Kind, &params, &e.State, &e.CreatedAt, &e.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Export{}, false, nil
	}
	if err != nil {
		return app.Export{}, false, err
	}
	if err := json.Unmarshal([]byte(params), &e.Params); err != nil {
		return app.Export{}, false, err
	}
	return e, true, nil
}

// FinishExport は出力の結果を書く。
func (x *Exports) FinishExport(ctx context.Context, e app.Export) error {
	_, err := x.q(ctx).Exec(ctx, `UPDATE export_file SET state = $2, error = $3, name = $4, content_type = $5, data = $6, finished_at = $7
WHERE id = $1`, e.ID, e.State, e.Error, e.Name, e.ContentType, e.Data, e.FinishedAt)
	return err
}

// MarkExportDownloaded は取り出した時刻を書く。
func (x *Exports) MarkExportDownloaded(ctx context.Context, id uuid.UUID, at time.Time) error {
	_, err := x.q(ctx).Exec(ctx, `UPDATE export_file SET downloaded_at = $2 WHERE id = $1`, id, at)
	return err
}

// DeleteExpiredExports は期限を過ぎた出力の行を消す。
func (x *Exports) DeleteExpiredExports(ctx context.Context, now time.Time) (int64, error) {
	tag, err := x.q(ctx).Exec(ctx, `DELETE FROM export_file WHERE expires_at < $1`, now)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// FiscalYearNumber は年度の西暦を返す。
func (x *Exports) FiscalYearNumber(ctx context.Context, fiscalYearID uuid.UUID) (int, error) {
	var n int
	err := x.q(ctx).QueryRow(ctx, `SELECT number FROM fiscal_year WHERE id = $1`, fiscalYearID).Scan(&n)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, domain.ErrNotFound
	}
	return n, err
}

// RequirementName は要件の名前を返す。
func (x *Exports) RequirementName(ctx context.Context, requirementID uuid.UUID) (string, error) {
	var name string
	err := x.q(ctx).QueryRow(ctx, `SELECT name FROM requirement WHERE id = $1`, requirementID).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", domain.ErrNotFound
	}
	return name, err
}

// ExhibitorRows は出展可の参加を団体名・種類の順に返す（代表者と担当教員は名前の順）。
func (x *Exports) ExhibitorRows(ctx context.Context, fiscalYearID uuid.UUID, kind string) ([]app.ExhibitorRow, error) {
	rows, err := x.q(ctx).Query(ctx, `SELECT o.name, p.name, p.kind, COALESCE(p.location, ''), COALESCE(p.customer_code, ''),
  ARRAY(SELECT pe.display_name FROM membership m JOIN person pe ON pe.id = m.person_id
        WHERE m.participation_id = p.id AND m.role = 'representative' ORDER BY pe.display_name, pe.id),
  ARRAY(SELECT pe.display_name FROM participation_advisor pt JOIN person pe ON pe.id = pt.person_id
        WHERE pt.participation_id = p.id ORDER BY pe.display_name, pe.id)
FROM participation p JOIN organization o ON o.id = p.organization_id
WHERE p.fiscal_year_id = $1 AND p.status = 'ready' AND ($2 = '' OR p.kind = $2)
ORDER BY o.name, p.kind, p.id`, fiscalYearID, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.ExhibitorRow{}
	for rows.Next() {
		var r app.ExhibitorRow
		if err := rows.Scan(&r.OrganizationName, &r.Name, &r.Kind, &r.Location, &r.CustomerCode, &r.Representatives, &r.Teachers); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ApprovedRevisions は要件の承認済みの提出の、最新の改訂を団体名の順に返す。
func (x *Exports) ApprovedRevisions(ctx context.Context, requirementID uuid.UUID, kind string) ([]app.ExportRevision, error) {
	rows, err := x.q(ctx).Query(ctx, `SELECT s.id, o.name, p.name, rv.number, rv.data::text, rv.file_ids::text, rv.submitted_at, COALESCE(rv.form_version_id, r.form_version_id)
FROM submission s
JOIN requirement r ON r.id = s.requirement_id
JOIN participation p ON p.id = s.participation_id
JOIN organization o ON o.id = p.organization_id
JOIN LATERAL (SELECT number, data, file_ids, submitted_at, form_version_id FROM revision WHERE submission_id = s.id ORDER BY number DESC LIMIT 1) rv ON true
WHERE s.requirement_id = $1 AND s.status = 'approved' AND ($2 = '' OR p.kind = $2)
ORDER BY o.name, p.id, s.id`, requirementID, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.ExportRevision{}
	for rows.Next() {
		var r app.ExportRevision
		var data, files string
		if err := rows.Scan(&r.SubmissionID, &r.OrganizationName, &r.ParticipationName, &r.RevisionNumber, &data, &files, &r.SubmittedAt, &r.FormVersionID); err != nil {
			return nil, err
		}
		r.Data = json.RawMessage(data)
		if err := json.Unmarshal([]byte(files), &r.FileIDs); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// FileContents は添付の名前と中身を返す。中身のない添付は含めない。
func (x *Exports) FileContents(ctx context.Context, fileIDs []uuid.UUID) (map[uuid.UUID]app.FileContent, error) {
	out := map[uuid.UUID]app.FileContent{}
	if len(fileIDs) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(fileIDs))
	for _, id := range fileIDs {
		ids = append(ids, id.String())
	}
	rows, err := x.q(ctx).Query(ctx, `SELECT fo.id, fo.name, fo.encrypted, fb.data FROM file_object fo JOIN file_blob fb ON fb.file_id = fo.id
WHERE fo.id::text = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var f app.FileContent
		if err := rows.Scan(&id, &f.Name, &f.Encrypted, &f.Data); err != nil {
			return nil, err
		}
		out[id] = f
	}
	return out, rows.Err()
}

// NameTagRows は ready の参加の、名札の五つの役割の所属を返す（種類で絞る。団体・参加・役割・名前の順）。
func (x *Exports) NameTagRows(ctx context.Context, fiscalYearID uuid.UUID, kind string) ([]app.NameTagRow, error) {
	rows, err := x.q(ctx).Query(ctx, `SELECT m.role, pe.display_name, o.name, p.name
FROM membership m
JOIN participation p ON p.id = m.participation_id
JOIN organization o ON o.id = p.organization_id
JOIN person pe ON pe.id = m.person_id
WHERE p.fiscal_year_id = $1 AND p.status = 'ready' AND m.role IN ('representative', 'cook', 'seller', 'ingredient_manager')
  AND ($2 = '' OR p.kind = $2)
ORDER BY o.name, p.id, m.role, pe.display_name, pe.id`, fiscalYearID, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.NameTagRow{}
	for rows.Next() {
		var r app.NameTagRow
		if err := rows.Scan(&r.Role, &r.PersonName, &r.OrganizationName, &r.ParticipationName); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
