package pg

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/services/pos/internal/pos/app"
	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

func (s *Store) DailySales(ctx context.Context, shop uuid.UUID, day time.Time) (*app.DailySales, error) {
	out := &app.DailySales{Day: day, Products: []app.ProductSales{}}
	if err := s.q(ctx).QueryRow(ctx, `SELECT coalesce(sum(total), 0), count(*)
FROM pos_order WHERE shop_id = $1 AND business_day = $2 AND kitchen_status <> 'cancelled'`, shop, day).Scan(&out.Total, &out.Orders); err != nil {
		return nil, err
	}
	rows, err := s.q(ctx).Query(ctx, `SELECT i.product_id, (array_agg(p.name))[1], sum(i.qty), sum(i.qty * i.unit_price)
FROM pos_order o JOIN pos_order_item i ON i.order_id = o.id JOIN pos_product p ON p.id = i.product_id
WHERE o.shop_id = $1 AND o.business_day = $2 AND o.kitchen_status <> 'cancelled'
GROUP BY i.product_id ORDER BY sum(i.qty * i.unit_price) DESC, 2`, shop, day)
	if err != nil {
		return nil, err
	}
	out.Products, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.ProductSales, error) {
		var p app.ProductSales
		err := r.Scan(&p.ProductID, &p.Name, &p.Qty, &p.Sales)
		return p, err
	})
	return out, err
}

func (s *Store) Overview(ctx context.Context, day time.Time) ([]app.ShopSummary, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+shopCols+`, '',
  (SELECT count(*) FROM pos_order o WHERE o.shop_id = s.id AND o.kitchen_status IN ('received', 'cooking', 'ready')),
  (SELECT count(*) FROM pos_product p WHERE p.shop_id = s.id AND p.visible AND p.sold_out),
  (SELECT coalesce(sum(total), 0) FROM pos_order o WHERE o.shop_id = s.id AND o.business_day = $1 AND o.kitchen_status <> 'cancelled'),
  (SELECT count(*) FROM pos_order o WHERE o.shop_id = s.id AND o.business_day = $1 AND o.kitchen_status <> 'cancelled')
FROM pos_shop s ORDER BY s.name, s.code`, day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.ShopSummary{}
	for rows.Next() {
		var sum app.ShopSummary
		var role string
		sh, err := scanShop(rows, &role, &sum.Queue, &sum.SoldOutCount, &sum.Total, &sum.Orders)
		if err != nil {
			return nil, err
		}
		sh.MyRole = domain.RoleNone
		sum.Shop = *sh
		out = append(out, sum)
	}
	return out, rows.Err()
}

// rangeWhere は営業日の範囲の条件（零なら端を決めない）。引数は $2・$3 に入る（$1 は店舗）。
const rangeWhere = `AND ($2::date IS NULL OR o.business_day >= $2::date) AND ($3::date IS NULL OR o.business_day <= $3::date)`

// rangeWhereNoShop は店舗で絞らない範囲の条件。引数は $1・$2 に入る。
const rangeWhereNoShop = `AND ($1::date IS NULL OR o.business_day >= $1::date) AND ($2::date IS NULL OR o.business_day <= $2::date)`

func dayArg(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}

func (s *Store) ShopDayProducts(ctx context.Context, shop uuid.UUID, r app.DayRange) ([]app.DayProductSales, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT o.business_day, i.product_id, (array_agg(p.name))[1], sum(i.qty), sum(i.qty * i.unit_price)
FROM pos_order o JOIN pos_order_item i ON i.order_id = o.id JOIN pos_product p ON p.id = i.product_id
WHERE o.shop_id = $1 AND o.kitchen_status <> 'cancelled' `+rangeWhere+`
GROUP BY o.business_day, i.product_id ORDER BY o.business_day, sum(i.qty * i.unit_price) DESC, (array_agg(p.name))[1]`,
		shop, dayArg(r.From), dayArg(r.To))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.DayProductSales, error) {
		var p app.DayProductSales
		err := row.Scan(&p.Day, &p.ProductID, &p.Name, &p.Qty, &p.Sales)
		return p, err
	})
}

func (s *Store) ShopDayTotals(ctx context.Context, shop uuid.UUID, r app.DayRange) ([]app.DayTotal, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT o.business_day, count(*), coalesce(sum(o.total), 0)
FROM pos_order o WHERE o.shop_id = $1 AND o.kitchen_status <> 'cancelled' `+rangeWhere+`
GROUP BY o.business_day ORDER BY o.business_day`, shop, dayArg(r.From), dayArg(r.To))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.DayTotal, error) {
		var t app.DayTotal
		err := row.Scan(&t.Day, &t.Orders, &t.Total)
		return t, err
	})
}

func (s *Store) ShopDays(ctx context.Context, r app.DayRange) ([]app.ShopDaySales, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT o.business_day, s.id, s.name, count(*), coalesce(sum(o.total), 0)
FROM pos_order o JOIN pos_shop s ON s.id = o.shop_id
WHERE o.kitchen_status <> 'cancelled' `+rangeWhereNoShop+`
GROUP BY o.business_day, s.id, s.name, s.code ORDER BY o.business_day, s.name, s.code`, dayArg(r.From), dayArg(r.To))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (app.ShopDaySales, error) {
		var d app.ShopDaySales
		err := row.Scan(&d.Day, &d.ShopID, &d.Name, &d.Orders, &d.Sales)
		return d, err
	})
}
