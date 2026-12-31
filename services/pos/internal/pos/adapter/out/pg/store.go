// Package pg は模擬店のレジ（SPEC-21 §5）の永続化。
package pg

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/pos/internal/pos/app"
	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// Store は app.Store の実装。
type Store struct{ R *tx.PgxRunner }

// NewStore は Store を作る。
func NewStore(r *tx.PgxRunner) *Store { return &Store{R: r} }

var _ app.Store = (*Store)(nil)

func (s *Store) q(ctx context.Context) tx.Querier { return s.R.Querier(ctx) }

const shopCols = `s.id, s.participation_id, s.code, s.name, s.place, s.status, s.mobile_enabled, s.mobile_queue_limit,
  s.settings, s.locked, s.version, s.created_at, s.updated_at`

func scanShop(row pgx.Row, extra ...any) (*app.Shop, error) {
	var sh app.Shop
	var settings []byte
	var locked []string
	dst := append([]any{&sh.ID, &sh.ParticipationID, &sh.Code, &sh.Name, &sh.Place, &sh.Status, &sh.MobileEnabled,
		&sh.MobileQueueLimit, &settings, &locked, &sh.Version, &sh.CreatedAt, &sh.UpdatedAt}, extra...)
	if err := row.Scan(dst...); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	sh.Settings = app.DefaultSettings
	if err := json.Unmarshal(settings, &sh.Settings); err != nil {
		return nil, err
	}
	sh.Locked = domain.Locks{}
	for _, l := range locked {
		sh.Locked = append(sh.Locked, domain.Lock(l))
	}
	return &sh, nil
}

func (s *Store) Shops(ctx context.Context, person uuid.UUID, all bool) ([]app.Shop, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+shopCols+`, r.role
FROM pos_shop s CROSS JOIN LATERAL (SELECT `+roleSQL("$1")+` AS role) r
WHERE $2 OR r.role <> '' ORDER BY s.name, s.code`, person, all)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.Shop{}
	for rows.Next() {
		var role string
		sh, err := scanShop(rows, &role)
		if err != nil {
			return nil, err
		}
		sh.MyRole = domain.Role(role)
		out = append(out, *sh)
	}
	return out, rows.Err()
}

func (s *Store) Shop(ctx context.Context, id uuid.UUID) (*app.Shop, error) {
	return scanShop(s.q(ctx).QueryRow(ctx, `SELECT `+shopCols+` FROM pos_shop s WHERE s.id = $1`, id))
}

func (s *Store) ShopForUpdate(ctx context.Context, id uuid.UUID) (*app.Shop, error) {
	return scanShop(s.q(ctx).QueryRow(ctx, `SELECT `+shopCols+` FROM pos_shop s WHERE s.id = $1 FOR UPDATE`, id))
}

func (s *Store) ShopByParticipationForUpdate(ctx context.Context, participation uuid.UUID) (*app.Shop, error) {
	return scanShop(s.q(ctx).QueryRow(ctx, `SELECT `+shopCols+` FROM pos_shop s WHERE s.participation_id = $1 FOR UPDATE`, participation))
}

func lockStrings(ls domain.Locks) []string {
	out := make([]string, 0, len(ls))
	for _, l := range ls {
		out = append(out, string(l))
	}
	return out
}

func uniqueViolation(err error, constraint string) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505" && (constraint == "" || pe.ConstraintName == constraint)
}

func (s *Store) InsertShop(ctx context.Context, sh app.Shop) error {
	settings, err := json.Marshal(sh.Settings)
	if err != nil {
		return err
	}
	_, err = s.q(ctx).Exec(ctx, `INSERT INTO pos_shop (id, participation_id, code, name, place, status, mobile_enabled,
  mobile_queue_limit, settings, locked, version, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		sh.ID, sh.ParticipationID, sh.Code, sh.Name, sh.Place, sh.Status, sh.MobileEnabled, sh.MobileQueueLimit,
		settings, lockStrings(sh.Locked), sh.Version, sh.CreatedAt, sh.UpdatedAt)
	if uniqueViolation(err, "pos_shop_code_key") {
		return domain.ErrCodeTaken
	}
	if uniqueViolation(err, "pos_shop_participation_id_key") {
		return domain.ErrInvalid
	}
	return err
}

func (s *Store) UpdateShop(ctx context.Context, sh app.Shop) error {
	settings, err := json.Marshal(sh.Settings)
	if err != nil {
		return err
	}
	tag, err := s.q(ctx).Exec(ctx, `UPDATE pos_shop SET code = $2, name = $3, place = $4, status = $5, mobile_enabled = $6,
  mobile_queue_limit = $7, settings = $8, locked = $9, version = $10, updated_at = $11
WHERE id = $1 AND version = $10 - 1`,
		sh.ID, sh.Code, sh.Name, sh.Place, sh.Status, sh.MobileEnabled, sh.MobileQueueLimit, settings,
		lockStrings(sh.Locked), sh.Version, sh.UpdatedAt)
	if uniqueViolation(err, "pos_shop_code_key") {
		return domain.ErrCodeTaken
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrConflict
	}
	return nil
}

// roleSQL は人（placeholder の値）の店舗の役割の式。担当の名簿（手で割り当てた分）があればそれを使い、
// なければ参加の所属（SPEC-10）から決める（21-FR-02）。式は pos_shop を s として参照する。
// 代表者 → 店長、販売従事者・調理従事者・食材管理者 → 担当（domain.DirectoryRole と同じ）。
func roleSQL(person string) string {
	return `coalesce(
  (SELECT pm.role FROM pos_shop_member pm WHERE pm.shop_id = s.id AND pm.person_id = ` + person + `),
  (SELECT CASE WHEN bool_or(m.role = 'representative') THEN 'manager'
     WHEN bool_or(m.role IN ('seller', 'cook', 'ingredient_manager')) THEN 'staff' END
   FROM membership m WHERE m.participation_id = s.participation_id AND m.person_id = ` + person + `), '')`
}

func (s *Store) Role(ctx context.Context, shop, person uuid.UUID) (domain.Role, error) {
	var role string
	err := s.q(ctx).QueryRow(ctx, `SELECT `+roleSQL("$2")+` FROM pos_shop s WHERE s.id = $1`, shop, person).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.RoleNone, nil
	}
	return domain.Role(role), err
}

// DirectoryRole は参加の所属から決まる役割（名簿の割り当てを見ない）。店舗の名簿から外す前に使う（21-FR-02）。
func (s *Store) DirectoryRole(ctx context.Context, shop, person uuid.UUID) (domain.Role, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT m.role FROM membership m JOIN pos_shop s ON s.participation_id = m.participation_id
WHERE s.id = $1 AND m.person_id = $2`, shop, person)
	if err != nil {
		return domain.RoleNone, err
	}
	roles, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return domain.RoleNone, err
	}
	return domain.DirectoryRole(roles...), nil
}

// Members は店舗の担当者。手で割り当てた名簿と、参加の所属から決まる人（source は directory）を合わせる。
func (s *Store) Members(ctx context.Context, shop uuid.UUID) ([]app.Member, error) {
	rows, err := s.q(ctx).Query(ctx, `WITH dir AS (
  SELECT m.person_id, CASE WHEN bool_or(m.role = 'representative') THEN 'manager'
    WHEN bool_or(m.role IN ('seller', 'cook', 'ingredient_manager')) THEN 'staff' END AS role
  FROM membership m JOIN pos_shop s ON s.participation_id = m.participation_id
  WHERE s.id = $1 GROUP BY m.person_id),
ppl AS (
  SELECT person_id FROM pos_shop_member WHERE shop_id = $1
  UNION SELECT person_id FROM dir WHERE role IS NOT NULL)
SELECT p.id, p.display_name, p.email, coalesce(pm.role, dir.role) AS role,
  CASE WHEN pm.person_id IS NOT NULL THEN pm.source ELSE 'directory' END AS source
FROM ppl
JOIN person p ON p.id = ppl.person_id
LEFT JOIN pos_shop_member pm ON pm.shop_id = $1 AND pm.person_id = ppl.person_id
LEFT JOIN dir ON dir.person_id = ppl.person_id
ORDER BY role, p.display_name`, shop)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.Member, error) {
		var m app.Member
		var role string
		err := r.Scan(&m.PersonID, &m.Name, &m.Email, &role, &m.Source)
		m.Role = domain.Role(role)
		return m, err
	})
}

func (s *Store) PutMember(ctx context.Context, shop, person uuid.UUID, role domain.Role) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO pos_shop_member (shop_id, person_id, role) VALUES ($1, $2, $3)
ON CONFLICT (shop_id, person_id) DO UPDATE SET role = EXCLUDED.role, source = 'manual', updated_at = now()`, shop, person, role)
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23503" {
		return domain.ErrNotFound
	}
	return err
}

func (s *Store) DeleteMember(ctx context.Context, shop, person uuid.UUID) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `DELETE FROM pos_shop_member WHERE shop_id = $1 AND person_id = $2`, shop, person)
	return tag.RowsAffected() > 0, err
}

func (s *Store) Categories(ctx context.Context, shop uuid.UUID) ([]app.Category, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, shop_id, name, sort FROM pos_category WHERE shop_id = $1 ORDER BY sort, name`, shop)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.Category, error) {
		var c app.Category
		err := r.Scan(&c.ID, &c.ShopID, &c.Name, &c.Sort)
		return c, err
	})
}

func (s *Store) Category(ctx context.Context, shop, id uuid.UUID) (*app.Category, error) {
	var c app.Category
	err := s.q(ctx).QueryRow(ctx, `SELECT id, shop_id, name, sort FROM pos_category WHERE shop_id = $1 AND id = $2`, shop, id).
		Scan(&c.ID, &c.ShopID, &c.Name, &c.Sort)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	return &c, err
}

func (s *Store) InsertCategory(ctx context.Context, c app.Category) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO pos_category (id, shop_id, name, sort) VALUES ($1, $2, $3, $4)`, c.ID, c.ShopID, c.Name, c.Sort)
	return err
}

func (s *Store) UpdateCategory(ctx context.Context, c app.Category) error {
	_, err := s.q(ctx).Exec(ctx, `UPDATE pos_category SET name = $3, sort = $4, updated_at = now() WHERE shop_id = $1 AND id = $2`,
		c.ShopID, c.ID, c.Name, c.Sort)
	return err
}

func (s *Store) DeleteCategory(ctx context.Context, shop, id uuid.UUID) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `DELETE FROM pos_category WHERE shop_id = $1 AND id = $2`, shop, id)
	return tag.RowsAffected() > 0, err
}

const productCols = `id, shop_id, category_id, name, price, sort, needs_kitchen, mobile, visible, sold_out, stock, allergens, version, updated_at`

func scanProduct(r pgx.Row) (app.Product, error) {
	var p app.Product
	err := r.Scan(&p.ID, &p.ShopID, &p.CategoryID, &p.Name, &p.Price, &p.Sort, &p.NeedsKitchen, &p.Mobile, &p.Visible,
		&p.SoldOut, &p.Stock, &p.Allergens, &p.Version, &p.UpdatedAt)
	return p, err
}

func (s *Store) Products(ctx context.Context, shop uuid.UUID) ([]app.Product, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT `+productCols+` FROM pos_product WHERE shop_id = $1 ORDER BY sort, name`, shop)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.Product, error) { return scanProduct(r) })
}

func (s *Store) ProductForUpdate(ctx context.Context, shop, id uuid.UUID) (*app.Product, error) {
	q := `SELECT ` + productCols + ` FROM pos_product WHERE shop_id = $1 AND id = $2`
	if _, inTx := tx.From(ctx); inTx {
		q += ` FOR UPDATE`
	}
	p, err := scanProduct(s.q(ctx).QueryRow(ctx, q, shop, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Store) InsertProduct(ctx context.Context, p app.Product) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO pos_product (id, shop_id, category_id, name, price, sort, needs_kitchen, mobile,
  visible, sold_out, stock, version, updated_at, allergens) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)`,
		p.ID, p.ShopID, p.CategoryID, p.Name, p.Price, p.Sort, p.NeedsKitchen, p.Mobile, p.Visible, p.SoldOut, p.Stock,
		p.Version, p.UpdatedAt, p.Allergens)
	return err
}

func (s *Store) UpdateProduct(ctx context.Context, p app.Product) error {
	tag, err := s.q(ctx).Exec(ctx, `UPDATE pos_product SET category_id = $3, name = $4, price = $5, sort = $6,
  needs_kitchen = $7, mobile = $8, visible = $9, sold_out = $10, stock = $11, version = $12, updated_at = $13, allergens = $14
WHERE shop_id = $1 AND id = $2 AND version = $12 - 1`,
		p.ShopID, p.ID, p.CategoryID, p.Name, p.Price, p.Sort, p.NeedsKitchen, p.Mobile, p.Visible, p.SoldOut, p.Stock,
		p.Version, p.UpdatedAt, p.Allergens)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrConflict
	}
	return nil
}

// SortProducts は並び順だけを変える（版は上げない。編集中の人の保存を止めないため）。
func (s *Store) SortProducts(ctx context.Context, shop uuid.UUID, ids []uuid.UUID) error {
	var same bool
	if err := s.q(ctx).QueryRow(ctx, `SELECT (SELECT coalesce(array_agg(id ORDER BY id), '{}') FROM pos_product WHERE shop_id = $1)
  = (SELECT coalesce(array_agg(x ORDER BY x), '{}') FROM unnest($2::uuid[]) AS x)`, shop, ids).Scan(&same); err != nil {
		return err
	}
	if !same {
		return domain.ErrConflict
	}
	_, err := s.q(ctx).Exec(ctx, `UPDATE pos_product p SET sort = o.n
FROM unnest($2::uuid[]) WITH ORDINALITY AS o (id, n) WHERE p.shop_id = $1 AND p.id = o.id`, shop, ids)
	return err
}

func (s *Store) DeleteProduct(ctx context.Context, shop, id uuid.UUID) (bool, error) {
	tag, err := s.q(ctx).Exec(ctx, `DELETE FROM pos_product WHERE shop_id = $1 AND id = $2`, shop, id)
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23503" {
		return false, domain.ErrInUse
	}
	return tag.RowsAffected() > 0, err
}

func (s *Store) InsertStockLog(ctx context.Context, l app.StockLog) error {
	_, err := s.q(ctx).Exec(ctx, `INSERT INTO pos_stock_log (id, product_id, delta, stock, reason, order_id, actor, at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, l.ID, l.ProductID, l.Delta, l.Stock, l.Reason, l.OrderID, l.Actor, l.At)
	return err
}

func (s *Store) StockLogs(ctx context.Context, product uuid.UUID, limit int) ([]app.StockLog, error) {
	rows, err := s.q(ctx).Query(ctx, `SELECT id, product_id, delta, stock, reason, order_id, actor, at
FROM pos_stock_log WHERE product_id = $1 ORDER BY at DESC, id DESC LIMIT $2`, product, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (app.StockLog, error) {
		var l app.StockLog
		var reason string
		err := r.Scan(&l.ID, &l.ProductID, &l.Delta, &l.Stock, &reason, &l.OrderID, &l.Actor, &l.At)
		l.Reason = domain.StockReason(reason)
		return l, err
	})
}
