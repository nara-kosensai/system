package pg

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/services/pos/internal/pos/app"
	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// InsertNotice は店舗のお知らせを書く（21-FR-74）。
func (s *Store) InsertNotice(ctx context.Context, n app.Notice) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO pos_notice (id, shop_id, title, body, sent_by, created_at)
VALUES ($1, $2, $3, $4, $5, $6)`, n.ID, n.ShopID, n.Title, n.Body, n.SentBy, n.CreatedAt)
	return err
}

// Notices は店舗のお知らせ（新しい順、最大50件）と、person の未読の件数。
func (s *Store) Notices(ctx context.Context, shop, person uuid.UUID) ([]app.Notice, int, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT n.id, n.shop_id, n.title, n.body, n.sent_by, n.created_at,
  EXISTS (SELECT 1 FROM pos_notice_read r WHERE r.notice_id = n.id AND r.person_id = $2) AS read
FROM pos_notice n WHERE n.shop_id = $1 ORDER BY n.created_at DESC, n.id DESC LIMIT 50`, shop, person)
	if err != nil {
		return nil, 0, err
	}
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.Notice, error) {
		var n app.Notice
		err := r.Scan(&n.ID, &n.ShopID, &n.Title, &n.Body, &n.SentBy, &n.CreatedAt, &n.Read)
		return n, err
	})
	if err != nil {
		return nil, 0, err
	}
	var unread int
	err = s.q(ctx).QueryRow(ctx, `SELECT count(*) FROM pos_notice n WHERE n.shop_id = $1
  AND NOT EXISTS (SELECT 1 FROM pos_notice_read r WHERE r.notice_id = n.id AND r.person_id = $2)`, shop, person).Scan(&unread)
	return items, unread, err
}

// MarkNoticeRead は person が読んだ印をつける（二度目は何もしない）。店舗のお知らせがなければ ErrNotFound。
func (s *Store) MarkNoticeRead(ctx context.Context, shop, notice, person uuid.UUID, at time.Time) error {
	var ok bool
	if err := s.q(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pos_notice WHERE id = $1 AND shop_id = $2)`, notice, shop).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return domain.ErrNotFound
	}
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO pos_notice_read (notice_id, person_id, read_at) VALUES ($1, $2, $3)
ON CONFLICT (notice_id, person_id) DO NOTHING`, notice, person, at)
	return err
}
