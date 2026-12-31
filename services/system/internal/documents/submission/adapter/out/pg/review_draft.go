package pg

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fumikun/hr/services/system/internal/documents/submission/app"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

var _ app.ReviewDraftStore = (*Store)(nil)

// draftEditor は下書きの編集した人（JSON の形。review_draft.editors）。
type draftEditor struct {
	PersonID uuid.UUID `json:"personId"`
	At       time.Time `json:"at"`
}

// draftColumns は下書きを読む列（segments と editors は JSON の文字列で読む）。
const draftColumns = `id, submission_id, revision_id, stage_ord, kind, pointer, parent_id, body, segments::text, editors::text, version, created_by, created_at, updated_at`

// AddDraft は下書きを一つ足す。段に reason が既にあれば domain.ErrConflict（一意の制約で判る）。
func (s *Store) AddDraft(ctx context.Context, d app.ReviewDraft) error {
	segs, editors, err := encodeDraftJSON(d)
	if err != nil {
		return err
	}
	_, err = s.q(ctx).Exec(ctx, `INSERT INTO review_draft (id, submission_id, revision_id, stage_ord, kind, pointer, parent_id, body, segments, editors, version, created_by, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, $10::jsonb, $11, $12, $13, $14)`,
		d.ID, d.SubmissionID, d.RevisionID, d.StageOrd, d.Kind, d.Pointer, d.ParentID, d.Body, segs, editors, d.Version, d.CreatedBy, d.CreatedAt, d.UpdatedAt)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "review_draft_reason_idx" {
		return domain.ErrConflict
	}
	return err
}

// encodeDraftJSON は下書きの部分ごとの書いた人と編集した人を JSON にする。
func encodeDraftJSON(d app.ReviewDraft) (string, string, error) {
	segs := d.Segments
	if segs == nil {
		segs = []domain.Segment{}
	}
	segJSON, err := json.Marshal(segs)
	if err != nil {
		return "", "", err
	}
	eds := make([]draftEditor, 0, len(d.Editors))
	for _, e := range d.Editors {
		eds = append(eds, draftEditor{PersonID: e.PersonID, At: e.At})
	}
	edJSON, err := json.Marshal(eds)
	if err != nil {
		return "", "", err
	}
	return string(segJSON), string(edJSON), nil
}

// Draft は下書きを一つ返す。
func (s *Store) Draft(ctx context.Context, id uuid.UUID) (app.ReviewDraft, error) {
	row := s.q(ctx).QueryRow(ctx, `SELECT `+draftColumns+` FROM review_draft WHERE id = $1`, id)
	d, err := scanDraft(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.ReviewDraft{}, domain.ErrNotFound
	}
	return d, err
}

// Drafts は改訂・段の下書きを作った順に返す。
func (s *Store) Drafts(ctx context.Context, revisionID uuid.UUID, stageOrd int) ([]app.ReviewDraft, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+draftColumns+` FROM review_draft WHERE revision_id = $1 AND stage_ord = $2 ORDER BY created_at, id`, revisionID, stageOrd)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.ReviewDraft{}
	for rows.Next() {
		d, err := scanDraft(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// scanDraft は一行の下書きを読む。
func scanDraft(row interface{ Scan(dest ...any) error }) (app.ReviewDraft, error) {
	var d app.ReviewDraft
	var segs, editors string
	if err := row.Scan(&d.ID, &d.SubmissionID, &d.RevisionID, &d.StageOrd, &d.Kind, &d.Pointer, &d.ParentID, &d.Body,
		&segs, &editors, &d.Version, &d.CreatedBy, &d.CreatedAt, &d.UpdatedAt); err != nil {
		return app.ReviewDraft{}, err
	}
	if err := json.Unmarshal([]byte(segs), &d.Segments); err != nil {
		return app.ReviewDraft{}, err
	}
	var eds []draftEditor
	if err := json.Unmarshal([]byte(editors), &eds); err != nil {
		return app.ReviewDraft{}, err
	}
	for _, e := range eds {
		d.Editors = append(d.Editors, app.DraftEditor{PersonID: e.PersonID, At: e.At})
	}
	return d, nil
}

// UpdateDraft は版が expectedVersion のときだけ書き換える。違えば domain.ErrConflict（読んでから書く競合を残さない）。
func (s *Store) UpdateDraft(ctx context.Context, d app.ReviewDraft, expectedVersion int) error {
	segs, editors, err := encodeDraftJSON(d)
	if err != nil {
		return err
	}
	tag, err := s.q(ctx).Exec(ctx, `UPDATE review_draft SET body = $3, segments = $4::jsonb, editors = $5::jsonb, version = $6, updated_at = $7
WHERE id = $1 AND version = $2`, d.ID, expectedVersion, d.Body, segs, editors, d.Version, d.UpdatedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrConflict
	}
	return nil
}

// DeleteDraft は版が expectedVersion のときだけ消す。違えば domain.ErrConflict。
func (s *Store) DeleteDraft(ctx context.Context, id uuid.UUID, expectedVersion int) error {
	tag, err := s.q(ctx).Exec(ctx, `DELETE FROM review_draft WHERE id = $1 AND version = $2`, id, expectedVersion)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrConflict
	}
	return nil
}

// DeleteDrafts は改訂・段の下書きを全部消す（段の終わり）。
func (s *Store) DeleteDrafts(ctx context.Context, revisionID uuid.UUID, stageOrd int) error {
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM review_draft WHERE revision_id = $1 AND stage_ord = $2`, revisionID, stageOrd)
	return err
}

// LockStage は提出の行を行ロック（FOR UPDATE）して、状態と段の順番を返す。段の終わりと書き込みを直列にする。
func (s *Store) LockStage(ctx context.Context, submissionID uuid.UUID) (string, int, error) {
	var status string
	var stage int
	err := s.q(ctx).QueryRow(ctx, `SELECT status, current_stage FROM submission WHERE id = $1 FOR UPDATE`, submissionID).Scan(&status, &stage)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", 0, domain.ErrNotFound
	}
	return status, stage, err
}
