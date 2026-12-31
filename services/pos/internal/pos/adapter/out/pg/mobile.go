package pg

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/services/pos/internal/pos/app"
	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

var _ app.MobileStore = (*Store)(nil)

// mobilePausedKey は委員会の全店舗のモバイルの受付の停止（settings）。
const mobilePausedKey = "pos.mobile_paused"

func (s *Store) ShopByCode(ctx context.Context, code string) (*app.Shop, error) {
	return scanShop(s.q(ctx).QueryRow(ctx, `SELECT `+shopCols+` FROM pos_shop s WHERE s.code = $1`, code))
}

func (s *Store) MobilePaused(ctx context.Context) (bool, error) {
	var raw []byte
	err := s.q(ctx).QueryRow(ctx, `SELECT value FROM settings WHERE key = $1`, mobilePausedKey).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var v bool
	_ = json.Unmarshal(raw, &v)
	return v, nil
}

func (s *Store) SetMobilePaused(ctx context.Context, paused bool) error {
	b, _ := json.Marshal(paused)
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1, $2)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, mobilePausedKey, b)
	return err
}

func (s *Store) Waiting(ctx context.Context, shop uuid.UUID, day time.Time, beforeSeq int) (int, error) {
	var n int
	err := s.q(ctx).QueryRow(ctx, `SELECT count(*) FROM pos_order WHERE shop_id = $1 AND business_day = $2
  AND kitchen_status IN ('received', 'cooking') AND ($3 = 0 OR seq < $3)`, shop, day, beforeSeq).Scan(&n)
	return n, err
}

func (s *Store) OpenByDevice(ctx context.Context, device []byte, day time.Time) (int, error) {
	var n int
	err := s.q(ctx).QueryRow(ctx, `SELECT count(*) FROM pos_order WHERE device_hash = $1 AND business_day = $2
  AND kitchen_status IN ('received', 'cooking', 'ready')`, device, day).Scan(&n)
	return n, err
}

func (s *Store) OrderByToken(ctx context.Context, hash []byte) (*app.Order, *app.Shop, error) {
	var shop uuid.UUID
	var id uuid.UUID
	err := s.q(ctx).QueryRow(ctx, `SELECT shop_id, id FROM pos_order WHERE public_token_hash = $1`, hash).Scan(&shop, &id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	o, err := s.Order(ctx, shop, id, false)
	if err != nil {
		return nil, nil, err
	}
	sh, err := s.Shop(ctx, shop)
	if err != nil {
		return nil, nil, err
	}
	return o, sh, nil
}

func (s *Store) RateHit(ctx context.Context, key string, window time.Time) (int, error) {
	var n int
	err := s.q(ctx).QueryRow(ctx, `INSERT INTO rate_limit (key, window_start, count) VALUES ($1, $2, 1)
ON CONFLICT (key, window_start) DO UPDATE SET count = rate_limit.count + 1 RETURNING count`, key, window).Scan(&n)
	return n, err
}

func (s *Store) StaleMobile(ctx context.Context, shop uuid.UUID, before time.Time) ([]uuid.UUID, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id FROM pos_order WHERE shop_id = $1 AND source = 'mobile'
  AND kitchen_status IN ('received', 'ready') AND created_at < $2 ORDER BY created_at LIMIT 500`, shop, before)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

func (s *Store) InsertPushSub(ctx context.Context, p app.PushSub) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO pos_push_subscription (id, order_id, endpoint, p256dh, auth, created_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (order_id, endpoint) DO UPDATE SET p256dh = EXCLUDED.p256dh, auth = EXCLUDED.auth, updated_at = now()`,
		p.ID, p.OrderID, p.Endpoint, p.P256dh, p.Auth, p.At)
	return err
}

func (s *Store) CountPushSubs(ctx context.Context, order uuid.UUID) (int, error) {
	var n int
	err := s.q(ctx).QueryRow(ctx, `SELECT count(*) FROM pos_push_subscription WHERE order_id = $1`, order).Scan(&n)
	return n, err
}

const pushTargetSQL = `SELECT p.id, p.order_id, p.endpoint, p.p256dh, p.auth, p.created_at, o.kitchen_status, o.number, s.name, s.code
FROM pos_push_subscription p JOIN pos_order o ON o.id = p.order_id JOIN pos_shop s ON s.id = o.shop_id`

func scanTargets(rows pgx.Rows, err error) ([]app.PushTarget, error) {
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.PushTarget, error) {
		var t app.PushTarget
		var k string
		err := r.Scan(&t.Sub.ID, &t.Sub.OrderID, &t.Sub.Endpoint, &t.Sub.P256dh, &t.Sub.Auth, &t.Sub.At, &k, &t.Number,
			&t.ShopName, &t.ShopCode)
		t.Kitchen = domain.KitchenStatus(k)
		return t, err
	})
}

func (s *Store) PushTargets(ctx context.Context, order uuid.UUID) ([]app.PushTarget, error) {
	return scanTargets(s.q(ctx).Query(ctx, pushTargetSQL+` WHERE p.order_id = $1 AND p.notified_at IS NULL ORDER BY p.created_at`, order))
}

func (s *Store) ClaimReminders(ctx context.Context, before, now time.Time, limit int) ([]app.PushTarget, error) {
	return scanTargets(s.q(ctx).Query(ctx, `WITH c AS (
  UPDATE pos_push_subscription SET reminded_at = $2, updated_at = now()
  WHERE id IN (
    SELECT p.id FROM pos_push_subscription p JOIN pos_order o ON o.id = p.order_id
    WHERE p.reminded_at IS NULL AND p.notified_at IS NOT NULL AND o.kitchen_status = 'ready' AND o.ready_at < $1
    ORDER BY o.ready_at LIMIT $3 FOR UPDATE OF p SKIP LOCKED)
  RETURNING id)
`+pushTargetSQL+` WHERE p.id IN (SELECT id FROM c)`, before, now, limit))
}

func (s *Store) MarkPush(ctx context.Context, id uuid.UUID, notified time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE pos_push_subscription SET notified_at = $2, updated_at = now() WHERE id = $1`, id, notified)
	return err
}

func (s *Store) DeletePushSub(ctx context.Context, id uuid.UUID) error {
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM pos_push_subscription WHERE id = $1`, id)
	return err
}

func (s *Store) CleanupPush(ctx context.Context, before time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `DELETE FROM pos_push_subscription p USING pos_order o WHERE o.id = p.order_id
  AND (o.served_at < $1 OR o.cancelled_at < $1)`, before)
	return err
}
