// Package pg は受信箱の PostgreSQL 実装。
package pg

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/notify/app"
	"github.com/fumikun/hr/services/system/internal/notify/domain"
)

// Store は app.Store の PostgreSQL 実装。
type Store struct{ R *tx.PgxRunner }

var _ app.Store = (*Store)(nil)

// NewStore は Store を作る。
func NewStore(r *tx.PgxRunner) *Store { return &Store{R: r} }

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

// InsertItem は項目を作る。
func (s *Store) InsertItem(ctx context.Context, it app.Item) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO inbox_item (id, person_id, kind, title, body, link, due_at, priority, source, created_at, announcement_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		it.ID, it.PersonID, it.Kind, it.Title, it.Body, it.Link, it.DueAt, it.Priority, it.Source, it.CreatedAt, it.AnnouncementID)
	return err
}

// ListItems は人の受信箱を返す。完了したやることは出さない（12-FR-01）。
// 並びは期限の近い順（期限切れが上、期限なしは後）、次に作成の新しい順（12-FR-04）。
func (s *Store) ListItems(ctx context.Context, personID uuid.UUID, f app.Filter) ([]app.Item, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT i.id, i.person_id, i.kind, i.title, i.body, i.link, i.due_at, i.priority, i.source, i.created_at, i.read_at, i.done_at, `+attachSQL("i.announcement_id")+`
FROM inbox_item i
WHERE i.person_id = $1 AND i.done_at IS NULL
  AND ($2 = '' OR i.kind = $2)
  AND (NOT $3 OR i.read_at IS NULL)
ORDER BY (i.due_at IS NULL), i.due_at ASC, i.created_at DESC`, personID, f.Kind, f.UnreadOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.Item
	for rows.Next() {
		var it app.Item
		var atts []byte
		if err := rows.Scan(&it.ID, &it.PersonID, &it.Kind, &it.Title, &it.Body, &it.Link, &it.DueAt, &it.Priority, &it.Source, &it.CreatedAt, &it.ReadAt, &it.DoneAt, &atts); err != nil {
			return nil, err
		}
		if it.Attachments, err = decodeAttachments(atts); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// attachNames は、項目のお知らせの添付の名前（順番どおり）。お知らせでなければ空の配列。配信の本文の組み立てに使う。
const attachNames = `coalesce((SELECT array_agg(f.name ORDER BY x.ord) FROM announcement n CROSS JOIN LATERAL jsonb_array_elements_text(n.file_ids) WITH ORDINALITY AS x(id, ord)
  JOIN file_object f ON f.id = x.id::uuid AND f.deleted_at IS NULL WHERE n.id = i.announcement_id), '{}')`

// MarkItemRead は、その人の項目を既読にする。ほかの人の項目や、ない項目は domain.ErrNotFound。
func (s *Store) MarkItemRead(ctx context.Context, personID, id uuid.UUID, at time.Time) error {
	tag, err := s.q(ctx).Exec(ctx, `UPDATE inbox_item SET read_at = COALESCE(read_at, $3) WHERE id = $1 AND person_id = $2`, id, personID, at)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// CompleteItem はやることを完了にする。
func (s *Store) CompleteItem(ctx context.Context, id uuid.UUID, at time.Time) error {
	tag, err := s.q(ctx).Exec(ctx, `UPDATE inbox_item SET done_at = COALESCE(done_at, $2) WHERE id = $1 AND kind = 'todo'`, id, at)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// CountItems は人の未読と、未完了のやることの数を返す。
func (s *Store) CountItems(ctx context.Context, personID uuid.UUID) (app.Counts, error) {
	var c app.Counts
	err := s.q(ctx).QueryRow(ctx, `SELECT
  count(*) FILTER (WHERE read_at IS NULL AND done_at IS NULL),
  count(*) FILTER (WHERE kind = 'todo' AND done_at IS NULL)
FROM inbox_item WHERE person_id = $1`, personID).Scan(&c.Unread, &c.OpenTodos)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Counts{}, nil
	}
	return c, err
}

// RepresentativesOf は参加の代表者の人の ID を返す（12-FR-02。停止のお知らせの届け先）。
func (s *Store) RepresentativesOf(ctx context.Context, participationID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT person_id FROM membership WHERE participation_id = $1 AND role = 'representative' ORDER BY person_id`, participationID)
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

// PeopleByLegacyID は旧 users.id から人の ID を引く。いない人は入れない。
func (s *Store) PeopleByLegacyID(ctx context.Context, ids []int32) (map[int32]uuid.UUID, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT legacy_id, id FROM person WHERE legacy_id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int32]uuid.UUID{}
	for rows.Next() {
		var legacy int32
		var id uuid.UUID
		if err := rows.Scan(&legacy, &id); err != nil {
			return nil, err
		}
		out[legacy] = id
	}
	return out, rows.Err()
}

// InTx は、ひとまとまりの処理をトランザクションにする（配信の行ロック用）。
func (s *Store) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return s.R.Run(ctx, fn)
}

// Queue は項目の配信（メール・Push）を保留にする。
func (s *Store) Queue(ctx context.Context, itemID uuid.UUID, channel string, at time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO inbox_delivery (id, item_id, channel, status, attempts, next_attempt_at) VALUES ($1, $2, $3, 'pending', 0, $4)`,
		uuid.New(), itemID, channel, at)
	return err
}

// DueIDs は送る時刻が来ている保留中の配信の ID を、古い順に返す。
func (s *Store) DueIDs(ctx context.Context, now time.Time, limit int) ([]uuid.UUID, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id FROM inbox_delivery WHERE status = 'pending' AND next_attempt_at <= $1 ORDER BY next_attempt_at LIMIT $2`, now, limit)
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

// Lock は保留中で時刻が来ている一件を行ロック付きで取る。ほかで取られていれば ok は false。
func (s *Store) Lock(ctx context.Context, id uuid.UUID, now time.Time) (app.Pending, bool, error) {
	var p app.Pending
	err := s.q(ctx).QueryRow(ctx, `SELECT d.id, d.channel, i.person_id, d.attempts, i.priority, i.source, p.email, i.title, i.body, i.link, i.id, `+attachNames+`
FROM inbox_delivery d
JOIN inbox_item i ON i.id = d.item_id
JOIN person p ON p.id = i.person_id
WHERE d.id = $1 AND d.status = 'pending' AND d.next_attempt_at <= $2
FOR UPDATE OF d SKIP LOCKED`, id, now).Scan(&p.ID, &p.Channel, &p.PersonID, &p.Attempts, &p.Priority, &p.Source, &p.Email, &p.Title, &p.Body, &p.Link, &p.ItemID, &p.AttachmentNames)
	if errors.Is(err, pgx.ErrNoRows) {
		return app.Pending{}, false, nil
	}
	if err != nil {
		return app.Pending{}, false, err
	}
	return p, true, nil
}

// Mark は配信の結果を書く。
func (s *Store) Mark(ctx context.Context, id uuid.UUID, status string, attempts int, next time.Time, lastErr string, at time.Time) error {
	var sentAt *time.Time
	if status == "sent" {
		sentAt = &at
	}
	_, err := s.q(ctx).Exec(ctx, `UPDATE inbox_delivery SET status = $2, attempts = $3, next_attempt_at = $4, last_error = $5, sent_at = $6 WHERE id = $1`,
		id, status, attempts, next, lastErr, sentAt)
	return err
}

// Subscriptions は人の Web Push の購読を返す。
func (s *Store) Subscriptions(ctx context.Context, personID uuid.UUID) ([]app.Subscription, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, endpoint, p256dh, auth FROM inbox_push_subscription WHERE person_id = $1 ORDER BY created_at`, personID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.Subscription
	for rows.Next() {
		var sub app.Subscription
		if err := rows.Scan(&sub.ID, &sub.Endpoint, &sub.P256dh, &sub.Auth); err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

// DeleteSubscription は無効になった購読を消す。
func (s *Store) DeleteSubscription(ctx context.Context, id uuid.UUID) error {
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM inbox_push_subscription WHERE id = $1`, id)
	return err
}

// SaveSubscription は購読を書く。同じ endpoint は、持ち主と鍵を上書きする。
func (s *Store) SaveSubscription(ctx context.Context, personID uuid.UUID, sub app.Subscription, at time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO inbox_push_subscription (id, person_id, endpoint, p256dh, auth, created_at) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (endpoint) DO UPDATE SET person_id = EXCLUDED.person_id, p256dh = EXCLUDED.p256dh, auth = EXCLUDED.auth`,
		sub.ID, personID, sub.Endpoint, sub.P256dh, sub.Auth, at)
	return err
}

// RemoveSubscription は人の購読を endpoint で消す。ほかの人のものは消さない。
func (s *Store) RemoveSubscription(ctx context.Context, personID uuid.UUID, endpoint string) error {
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM inbox_push_subscription WHERE person_id = $1 AND endpoint = $2`, personID, endpoint)
	return err
}

// Prefs は人の経路の設定を返す。書いていない経路は既定（送る）。
func (s *Store) Prefs(ctx context.Context, personID uuid.UUID) (app.Prefs, error) {
	p := app.DefaultPrefs
	rows, err := s.q(ctx).Query(ctx, `SELECT channel, enabled FROM inbox_channel_pref WHERE person_id = $1`, personID)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		var ch string
		var on bool
		if err := rows.Scan(&ch, &on); err != nil {
			return p, err
		}
		if ch == app.ChannelEmail {
			p.Email = on
		} else {
			p.Push = on
		}
	}
	return p, rows.Err()
}

// SetPrefs は人の経路の設定を書く。
func (s *Store) SetPrefs(ctx context.Context, personID uuid.UUID, p app.Prefs) error {
	for ch, on := range map[string]bool{app.ChannelEmail: p.Email, app.ChannelPush: p.Push} {
		if _, err := s.q(ctx).Exec(ctx, `INSERT INTO inbox_channel_pref (person_id, channel, enabled) VALUES ($1, $2, $3)
ON CONFLICT (person_id, channel) DO UPDATE SET enabled = EXCLUDED.enabled`, personID, ch, on); err != nil {
			return err
		}
	}
	return nil
}

// Siblings は、同じ人・同じ出どころの、送る時刻が来ている保留中のメールを行ロック付きで取る（12-FR-14）。
func (s *Store) Siblings(ctx context.Context, p app.Pending, now time.Time) ([]app.Pending, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT d.id, d.channel, i.person_id, d.attempts, i.priority, i.source, p.email, i.title, i.body, i.link, i.id, `+attachNames+`
FROM inbox_delivery d
JOIN inbox_item i ON i.id = d.item_id
JOIN person p ON p.id = i.person_id
WHERE d.channel = 'email' AND d.status = 'pending' AND d.next_attempt_at <= $1
  AND i.person_id = $2 AND i.source = $3 AND i.priority = 0 AND d.id <> $4
ORDER BY d.next_attempt_at
LIMIT 20
FOR UPDATE OF d SKIP LOCKED`, now, p.PersonID, p.Source, p.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.Pending
	for rows.Next() {
		var q app.Pending
		if err := rows.Scan(&q.ID, &q.Channel, &q.PersonID, &q.Attempts, &q.Priority, &q.Source, &q.Email, &q.Title, &q.Body, &q.Link, &q.ItemID, &q.AttachmentNames); err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}
