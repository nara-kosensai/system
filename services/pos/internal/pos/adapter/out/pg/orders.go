package pg

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/pos/internal/pos/app"
	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

const orderCols = `id, shop_id, business_day, seq, number, source, kitchen_status, total, actor,
  created_at, ready_at, served_at, cancelled_at, public_token_hash, device_hash`

func scanOrder(r pgx.Row) (app.Order, error) {
	var o app.Order
	var src, ks string
	err := r.Scan(&o.ID, &o.ShopID, &o.BusinessDay, &o.Seq, &o.Number, &src, &ks, &o.Total, &o.Actor,
		&o.CreatedAt, &o.ReadyAt, &o.ServedAt, &o.CancelledAt, &o.TokenHash, &o.DeviceHash)
	o.Source, o.Kitchen = domain.Source(src), domain.KitchenStatus(ks)
	return o, err
}

func (s *Store) Order(ctx context.Context, shop, id uuid.UUID, forUpdate bool) (*app.Order, error) {
	q := `SELECT ` + orderCols + ` FROM pos_order WHERE shop_id = $1 AND id = $2`
	if _, inTx := tx.From(ctx); inTx && forUpdate {
		q += ` FOR UPDATE`
	}
	o, err := scanOrder(s.q(ctx).QueryRow(ctx, q, shop, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	list := []app.Order{o}
	if err := s.fill(ctx, list); err != nil {
		return nil, err
	}
	return &list[0], nil
}

// fill は注文の明細をまとめて読む。
func (s *Store) fill(ctx context.Context, list []app.Order) error {
	if len(list) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(list))
	idx := map[uuid.UUID]int{}
	for i, o := range list {
		ids[i], idx[o.ID] = o.ID, i
		list[i].Items = []app.OrderItem{}
	}
	rows, err := s.q(ctx).Query(ctx, `SELECT order_id, id, line, product_id, name, unit_price, qty, needs_kitchen, done_at
FROM pos_order_item WHERE order_id = ANY($1) ORDER BY order_id, line`, ids)
	if err != nil {
		return err
	}
	for rows.Next() {
		var oid uuid.UUID
		var it app.OrderItem
		if err := rows.Scan(&oid, &it.ID, &it.Line, &it.ProductID, &it.Name, &it.UnitPrice, &it.Qty, &it.NeedsKitchen, &it.DoneAt); err != nil {
			rows.Close()
			return err
		}
		list[idx[oid]].Items = append(list[idx[oid]].Items, it)
	}
	rows.Close()
	return rows.Err()
}

func (s *Store) OrderShop(ctx context.Context, id uuid.UUID) (uuid.UUID, bool, error) {
	var shop uuid.UUID
	err := s.q(ctx).QueryRow(ctx, `SELECT shop_id FROM pos_order WHERE id = $1`, id).Scan(&shop)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	return shop, err == nil, err
}

func (s *Store) NextSeq(ctx context.Context, shop uuid.UUID, day time.Time) (int, error) {
	// 店舗の行のロック（placeOrder の ShopForUpdate）の中で呼ぶので、同じ番号は出ない
	var n int
	err := s.q(ctx).QueryRow(ctx, `SELECT coalesce(max(seq), 0) + 1 FROM pos_order WHERE shop_id = $1 AND business_day = $2`, shop, day).Scan(&n)
	return n, err
}

func (s *Store) InsertOrder(ctx context.Context, o app.Order) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO pos_order (id, shop_id, business_day, seq, number, source, kitchen_status,
  total, actor, created_at, ready_at, served_at, cancelled_at, public_token_hash, device_hash)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`,
		o.ID, o.ShopID, o.BusinessDay, o.Seq, o.Number, o.Source, o.Kitchen, o.Total, o.Actor, o.CreatedAt,
		o.ReadyAt, o.ServedAt, o.CancelledAt, o.TokenHash, o.DeviceHash)
	if uniqueViolation(err, "pos_order_public_token_hash_key") {
		return domain.ErrInvalid // 来場者の端末が同じトークンを使い回した
	}
	if uniqueViolation(err, "pos_order_pkey") {
		return domain.ErrIDReused
	}
	if err != nil {
		return err
	}
	for _, it := range o.Items {
		if _, err := s.q(ctx).Exec(ctx, `INSERT INTO pos_order_item (id, order_id, line, product_id, name, unit_price, qty, needs_kitchen, done_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, it.ID, o.ID, it.Line, it.ProductID, it.Name, it.UnitPrice, it.Qty, it.NeedsKitchen, it.DoneAt); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) UpdateOrder(ctx context.Context, o app.Order) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE pos_order SET kitchen_status = $2, ready_at = $3, served_at = $4,
  cancelled_at = $5, updated_at = now() WHERE id = $1`, o.ID, o.Kitchen, o.ReadyAt, o.ServedAt, o.CancelledAt)
	return err
}

func (s *Store) SetItemDone(ctx context.Context, order, item uuid.UUID, at *time.Time) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE pos_order_item SET done_at = $3, updated_at = now() WHERE order_id = $1 AND id = $2`, order, item, at)
	return err
}

func (s *Store) InsertOrderEvent(ctx context.Context, order uuid.UUID, e app.OrderEvent) error {
	var detail []byte
	if len(e.Detail) > 0 {
		var err error
		if detail, err = json.Marshal(e.Detail); err != nil {
			return err
		}
	}
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO pos_order_event (order_id, kind, actor, detail, at) VALUES ($1, $2, $3, $4, $5)`,
		order, e.Kind, e.Actor, detail, e.At)
	return err
}

func (s *Store) OrderEvents(ctx context.Context, order uuid.UUID) ([]app.OrderEvent, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT kind, actor, detail, at FROM pos_order_event WHERE order_id = $1 ORDER BY id`, order)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.OrderEvent, error) {
		var e app.OrderEvent
		var detail []byte
		if err := r.Scan(&e.Kind, &e.Actor, &detail, &e.At); err != nil {
			return e, err
		}
		if len(detail) > 0 {
			if err := json.Unmarshal(detail, &e.Detail); err != nil {
				return e, err
			}
		}
		return e, nil
	})
}

func (s *Store) Orders(ctx context.Context, shop uuid.UUID, f app.OrderFilter) ([]app.Order, error) {
	var rows pgx.Rows
	var err error
	status := string(f.Status)
	switch f.View {
	case app.ViewKitchen:
		// 省略（空）なら受け渡し前のもの。状態を指定したら、その状態のもの（21-FR-26）
		rows, err = s.q(ctx).Query(ctx, `SELECT `+orderCols+` FROM pos_order
WHERE shop_id = $1 AND (CASE WHEN $3 = '' THEN kitchen_status IN ('received', 'cooking', 'ready') ELSE kitchen_status = $3 END)
ORDER BY created_at, seq LIMIT $2`, shop, f.Limit, status)
	default:
		rows, err = s.q(ctx).Query(ctx, `SELECT `+orderCols+` FROM pos_order
WHERE shop_id = $1 AND business_day = $2 AND ($3 = 0 OR seq < $3) AND ($5 = '' OR kitchen_status = $5)
ORDER BY seq DESC LIMIT $4`, shop, f.Day, f.Before, f.Limit, status)
	}
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.Order, error) { return scanOrder(r) })
	if err != nil {
		return nil, err
	}
	return list, s.fill(ctx, list)
}

func (s *Store) ProductsForUpdate(ctx context.Context, shop uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]*app.Product, error) {
	// 呼び出し側が ID の順に並べる。ORDER BY id でもロックの順をそろえる
	rows, err := s.q(ctx).Query(ctx, `SELECT `+productCols+` FROM pos_product WHERE shop_id = $1 AND id = ANY($2) ORDER BY id FOR UPDATE`, shop, ids)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.Product, error) { return scanProduct(r) })
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]*app.Product{}
	for i := range list {
		out[list[i].ID] = &list[i]
	}
	return out, nil
}
