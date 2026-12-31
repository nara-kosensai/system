package pg

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/services/system/internal/documents/submission/app"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

var _ app.CommentStore = (*Store)(nil)

// AddComment はコメントを一つ足す。
func (s *Store) AddComment(ctx context.Context, c app.Comment) error {
	var pointer *string
	if c.Pointer != "" {
		pointer = &c.Pointer
	}
	segments, err := encodeSegments(c.Segments)
	if err != nil {
		return err
	}
	_, err = s.q(ctx).Exec(ctx, `INSERT INTO comment (id, revision_id, pointer, parent_id, author_id, body, resolved_at, created_at, stage_ord, segments)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::jsonb)`, c.ID, c.RevisionID, pointer, c.ParentID, c.AuthorID, c.Body, c.ResolvedAt, c.CreatedAt,
		c.StageOrd, segments)
	return err
}

// encodeSegments は部分ごとの書いた人を JSON にする。なければ NULL（nil）。
func encodeSegments(segs []domain.Segment) (*string, error) {
	if segs == nil {
		return nil, nil
	}
	b, err := json.Marshal(segs)
	if err != nil {
		return nil, err
	}
	str := string(b)
	return &str, nil
}

// decodeSegments は JSON の部分ごとの書いた人を読む。NULL なら nil。
func decodeSegments(raw *string) ([]domain.Segment, error) {
	if raw == nil {
		return nil, nil
	}
	segs := []domain.Segment{}
	if err := json.Unmarshal([]byte(*raw), &segs); err != nil {
		return nil, err
	}
	return segs, nil
}

// Comment は一つ返す。
func (s *Store) Comment(ctx context.Context, id uuid.UUID) (app.Comment, error) {
	var c app.Comment
	var pointer *string
	var segments *string
	err := s.q(ctx).QueryRow(ctx, `SELECT id, revision_id, pointer, parent_id, author_id, body, resolved_at, created_at, stage_ord, segments::text
FROM comment WHERE id = $1`, id).
		Scan(&c.ID, &c.RevisionID, &pointer, &c.ParentID, &c.AuthorID, &c.Body, &c.ResolvedAt, &c.CreatedAt, &c.StageOrd, &segments)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Comment{}, domain.ErrNotFound
	}
	if err != nil {
		return app.Comment{}, err
	}
	if pointer != nil {
		c.Pointer = *pointer
	}
	c.Segments, err = decodeSegments(segments)
	return c, err
}

// Comments は改訂のコメントを作成順に返す。
func (s *Store) Comments(ctx context.Context, revisionID uuid.UUID) ([]app.Comment, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, revision_id, pointer, parent_id, author_id, body, resolved_at, created_at, stage_ord, segments::text
FROM comment WHERE revision_id = $1 ORDER BY created_at, id`, revisionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.Comment
	for rows.Next() {
		var c app.Comment
		var pointer, segments *string
		var stageOrd *int
		if err := rows.Scan(&c.ID, &c.RevisionID, &pointer, &c.ParentID, &c.AuthorID, &c.Body, &c.ResolvedAt, &c.CreatedAt, &stageOrd, &segments); err != nil {
			return nil, err
		}
		if pointer != nil {
			c.Pointer = *pointer
		}
		c.StageOrd = stageOrd
		if c.Segments, err = decodeSegments(segments); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ResolveComment は根のコメントを解決にする。
func (s *Store) ResolveComment(ctx context.Context, id uuid.UUID, at time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE comment SET resolved_at = $2 WHERE id = $1 AND resolved_at IS NULL`, id, at)
	return err
}
