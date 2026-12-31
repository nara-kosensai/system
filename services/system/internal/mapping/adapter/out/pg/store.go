// Package pg はマップの印の表（旧 Hono と同じ map_markers）の保存と、変更の通知（LISTEN/NOTIFY）。
package pg

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/mapping/app"
	"github.com/fumikun/hr/services/system/internal/mapping/domain"
)

// Channel は印の変更を全台に配る LISTEN/NOTIFY のチャンネル（16-FR-31）。
const Channel = "map_markers"

var _ app.Store = (*Store)(nil)

// Store は app.Store の実装。
type Store struct{ R *tx.PgxRunner }

// NewStore は保存の実装を作る。
func NewStore(r *tx.PgxRunner) *Store { return &Store{R: r} }

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

const cols = `id, kind, label, lng, lat, building_id, level, color, post_id, updated_at`

func scanMarker(row pgx.Row) (domain.Marker, error) {
	var m domain.Marker
	err := row.Scan(&m.ID, &m.Input.Kind, &m.Input.Label, &m.Input.Lng, &m.Input.Lat, &m.Input.BuildingID,
		&m.Input.Level, &m.Input.Color, &m.Input.PostID, &m.UpdatedAt)
	return m, err
}

func (s *Store) List(ctx context.Context) ([]domain.Marker, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+cols+` FROM map_markers ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Marker{}
	for rows.Next() {
		m, err := scanMarker(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) Get(ctx context.Context, id int) (domain.Marker, bool, error) {
	m, err := scanMarker(s.q(ctx).QueryRow(ctx, `SELECT `+cols+` FROM map_markers WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Marker{}, false, nil
	}
	return m, err == nil, err
}

func (s *Store) Insert(ctx context.Context, in domain.Input, by int) (domain.Marker, error) {
	return scanMarker(s.q(ctx).QueryRow(ctx, `INSERT INTO map_markers (kind, label, lng, lat, building_id, level, color, post_id, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING `+cols,
		in.Kind, in.Label, in.Lng, in.Lat, in.BuildingID, in.Level, in.Color, in.PostID, by))
}

func (s *Store) Update(ctx context.Context, id int, in domain.Input, by int) (domain.Marker, error) {
	return scanMarker(s.q(ctx).QueryRow(ctx, `UPDATE map_markers SET kind = $2, label = $3, lng = $4, lat = $5, building_id = $6,
level = $7, color = $8, post_id = $9, updated_at = now(), updated_by = $10 WHERE id = $1 RETURNING `+cols,
		id, in.Kind, in.Label, in.Lng, in.Lat, in.BuildingID, in.Level, in.Color, in.PostID, by))
}

func (s *Store) Delete(ctx context.Context, id int) error {
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM map_markers WHERE id = $1`, id)
	return err
}

func (s *Store) PostExists(ctx context.Context, id int) (bool, error) {
	var ok bool
	err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM posts WHERE id = $1)`, id).Scan(&ok)
	return ok, err
}

// Notify は変更を NOTIFY する。トランザクションの中なら、コミットのときに全台へ届く。
// 通知は操作と印の番号だけ（数十バイト）なので、8000 バイトの上限には近づかない。
func (s *Store) Notify(ctx context.Context, op string, id int) error {
	payload, err := json.Marshal(map[string]any{"op": op, "id": id})
	if err != nil {
		return err
	}
	_, err = s.q(ctx).Exec(ctx, `SELECT pg_notify($1, $2)`, Channel, string(payload))
	return err
}
