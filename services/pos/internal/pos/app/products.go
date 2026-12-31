package app

import (
	"context"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// Catalog は店舗のカテゴリと商品（レジ・キッチン・商品の画面が1回で取る）。
type Catalog struct {
	Categories []Category
	Products   []Product
}

// GetCatalog はカテゴリと商品を並び順で返す（担当なら見られる）。
func (s *Service) GetCatalog(ctx context.Context, a Actor, shop uuid.UUID) (*Catalog, error) {
	if _, err := s.access(ctx, a, shop); err != nil {
		return nil, err
	}
	cs, err := s.Store.Categories(ctx, shop)
	if err != nil {
		return nil, err
	}
	ps, err := s.Store.Products(ctx, shop)
	if err != nil {
		return nil, err
	}
	return &Catalog{Categories: cs, Products: ps}, nil
}

// lockedShop は店長の操作の前に、店舗の固定を読み、立場を確かめる。
func (s *Service) lockedShop(ctx context.Context, a Actor, shop uuid.UUID, l domain.Lock) (domain.Access, error) {
	acc, err := s.need(ctx, a, shop, canManage)
	if err != nil {
		return acc, err
	}
	sh, err := s.Store.Shop(ctx, shop)
	if err != nil {
		return acc, err
	}
	return acc, acc.CheckLock(sh.Locked, l)
}

// CreateCategory はカテゴリを足す（店長・委員会。商品の固定に従う）。
func (s *Service) CreateCategory(ctx context.Context, a Actor, shop uuid.UUID, name string, sort int) (*Category, error) {
	n, err := domain.NormalizeName(name, 20)
	if err != nil {
		return nil, err
	}
	c := Category{ID: s.IDs.New(), ShopID: shop, Name: n, Sort: sort}
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		if _, err := s.lockedShop(ctx, a, shop, domain.LockProducts); err != nil {
			return err
		}
		if err := s.Store.InsertCategory(ctx, c); err != nil {
			return err
		}
		return s.publish(ctx, shop, "catalog", nil)
	})
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// UpdateCategory はカテゴリの名前・並び順を変える（店長・委員会）。
func (s *Service) UpdateCategory(ctx context.Context, a Actor, shop, id uuid.UUID, name *string, sort *int) (*Category, error) {
	var out *Category
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		if _, err := s.need(ctx, a, shop, canManage); err != nil {
			return err
		}
		c, err := s.Store.Category(ctx, shop, id)
		if err != nil {
			return err
		}
		if name != nil {
			n, err := domain.NormalizeName(*name, 20)
			if err != nil {
				return err
			}
			c.Name = n
		}
		if sort != nil {
			c.Sort = *sort
		}
		out = c
		if err := s.Store.UpdateCategory(ctx, *c); err != nil {
			return err
		}
		return s.publish(ctx, shop, "catalog", nil)
	})
	return out, err
}

// DeleteCategory はカテゴリを消す。商品はカテゴリなしになる（店長・委員会。商品の固定に従う）。
func (s *Service) DeleteCategory(ctx context.Context, a Actor, shop, id uuid.UUID) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if _, err := s.lockedShop(ctx, a, shop, domain.LockProducts); err != nil {
			return err
		}
		ok, err := s.Store.DeleteCategory(ctx, shop, id)
		if err == nil && !ok {
			err = domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		return s.publish(ctx, shop, "catalog", nil)
	})
}

// ProductInput は商品の作成・変更の入力。変更では nil の項目は変えない。
type ProductInput struct {
	CategoryID    *uuid.UUID
	ClearCategory bool
	Name          *string
	Price         *int
	Sort          *int
	NeedsKitchen  *bool
	Mobile        *bool
	Visible       *bool
	// Allergens はアレルゲン（21-FR-10）。空は「該当なし」。ClearAllergens で未登録に戻す
	Allergens      *[]string
	ClearAllergens bool
	// Stock は在庫を数えるときの初期の残数。作成のときだけ使う（変更は AdjustStock）
	Stock *int
	// Counting は在庫を数えるかの切り替え（変更のとき）。false で数えるのをやめる。true で0から数え始める
	Counting *bool
}

func (s *Service) checkCategory(ctx context.Context, shop uuid.UUID, id *uuid.UUID) error {
	if id == nil {
		return nil
	}
	if _, err := s.Store.Category(ctx, shop, *id); err != nil {
		return domain.ErrInvalid
	}
	return nil
}

// CreateProduct は商品を足す（店長・委員会。商品の固定に従う）。
func (s *Service) CreateProduct(ctx context.Context, a Actor, shop uuid.UUID, in ProductInput) (*Product, error) {
	if in.Name == nil || in.Price == nil {
		return nil, domain.ErrInvalid
	}
	name, err := domain.NormalizeName(*in.Name, 40)
	if err != nil {
		return nil, err
	}
	if err := domain.CheckPrice(*in.Price); err != nil {
		return nil, err
	}
	p := Product{ID: s.IDs.New(), ShopID: shop, CategoryID: in.CategoryID, Name: name, Price: *in.Price,
		NeedsKitchen: true, Mobile: true, Visible: true, Version: 1, UpdatedAt: s.Clock.Now()}
	if in.Sort != nil {
		p.Sort = *in.Sort
	}
	if in.NeedsKitchen != nil {
		p.NeedsKitchen = *in.NeedsKitchen
	}
	if in.Mobile != nil {
		p.Mobile = *in.Mobile
	}
	if in.Visible != nil {
		p.Visible = *in.Visible
	}
	if in.Allergens != nil {
		if p.Allergens, err = domain.NormalizeAllergens(*in.Allergens); err != nil {
			return nil, err
		}
	}
	if in.Stock != nil {
		if *in.Stock < 0 || *in.Stock > domain.MaxStock {
			return nil, domain.ErrInvalid
		}
		v := *in.Stock
		p.Stock, p.SoldOut = &v, v == 0
	}
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		acc, err := s.lockedShop(ctx, a, shop, domain.LockProducts)
		if err != nil {
			return err
		}
		if err := s.checkCategory(ctx, shop, p.CategoryID); err != nil {
			return err
		}
		if in.Sort == nil {
			// 並び順の指定がなければ、いちばん後ろに足す
			ps, err := s.Store.Products(ctx, shop)
			if err != nil {
				return err
			}
			p.Sort = nextSort(ps)
		}
		if err := s.Store.InsertProduct(ctx, p); err != nil {
			return err
		}
		if err := s.record(ctx, a, "pos.product.create", "pos_product", p.ID.String(),
			withRemote(map[string]any{"price": p.Price}, acc)); err != nil {
			return err
		}
		return s.publish(ctx, shop, "catalog", nil)
	})
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// UpdateProduct は商品を変える（店長・委員会）。価格は価格の固定に従い、変えたら操作履歴に残す。
func (s *Service) UpdateProduct(ctx context.Context, a Actor, shop, id uuid.UUID, version int, in ProductInput) (*Product, error) {
	var out *Product
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		acc, err := s.need(ctx, a, shop, canManage)
		if err != nil {
			return err
		}
		p, err := s.Store.ProductForUpdate(ctx, shop, id)
		if err != nil {
			return err
		}
		if p.Version != version {
			return domain.ErrConflict
		}
		if in.Name != nil {
			n, err := domain.NormalizeName(*in.Name, 40)
			if err != nil {
				return err
			}
			p.Name = n
		}
		var priceChange map[string]any
		if in.Price != nil && *in.Price != p.Price {
			if err := domain.CheckPrice(*in.Price); err != nil {
				return err
			}
			sh, err := s.Store.Shop(ctx, shop)
			if err != nil {
				return err
			}
			if err := acc.CheckLock(sh.Locked, domain.LockPrices); err != nil {
				return err
			}
			priceChange = withRemote(map[string]any{"from": p.Price, "to": *in.Price}, acc)
			p.Price = *in.Price
		}
		if in.ClearCategory {
			p.CategoryID = nil
		} else if in.CategoryID != nil {
			if err := s.checkCategory(ctx, shop, in.CategoryID); err != nil {
				return err
			}
			p.CategoryID = in.CategoryID
		}
		if in.Sort != nil {
			p.Sort = *in.Sort
		}
		if in.NeedsKitchen != nil {
			p.NeedsKitchen = *in.NeedsKitchen
		}
		if in.Mobile != nil {
			p.Mobile = *in.Mobile
		}
		if in.Visible != nil {
			p.Visible = *in.Visible
		}
		if in.ClearAllergens {
			p.Allergens = nil
		} else if in.Allergens != nil {
			v, err := domain.NormalizeAllergens(*in.Allergens)
			if err != nil {
				return err
			}
			p.Allergens = v
		}
		if in.Counting != nil {
			switch {
			case !*in.Counting:
				p.Stock = nil
			case p.Stock == nil:
				z := 0
				p.Stock, p.SoldOut = &z, true
			}
		}
		p.Version++
		p.UpdatedAt = s.Clock.Now()
		if err := s.Store.UpdateProduct(ctx, *p); err != nil {
			return err
		}
		if priceChange != nil {
			if err := s.record(ctx, a, "pos.product.price", "pos_product", id.String(), priceChange); err != nil {
				return err
			}
		}
		out = p
		return s.publish(ctx, shop, "catalog", nil)
	})
	return out, err
}

// nextSort は、いちばん後ろの並び順の次の値。
func nextSort(ps []Product) int {
	n := 0
	for _, p := range ps {
		n = max(n, p.Sort)
	}
	return n + 1
}

// SortProducts は商品の並び順を ids の順にする（店長・委員会。21-FR-15）。
// ids は店舗のすべての商品。ほかの人が商品を足した・消したあとの古い並びは ErrConflict。
func (s *Service) SortProducts(ctx context.Context, a Actor, shop uuid.UUID, ids []uuid.UUID) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if _, err := s.need(ctx, a, shop, canManage); err != nil {
			return err
		}
		if err := s.Store.SortProducts(ctx, shop, ids); err != nil {
			return err
		}
		return s.publish(ctx, shop, "catalog", nil)
	})
}

// DeleteProduct は商品を消す（店長・委員会。商品の固定に従う）。注文のある商品は段2から「隠す」だけにする。
func (s *Service) DeleteProduct(ctx context.Context, a Actor, shop, id uuid.UUID) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		acc, err := s.lockedShop(ctx, a, shop, domain.LockProducts)
		if err != nil {
			return err
		}
		ok, err := s.Store.DeleteProduct(ctx, shop, id)
		if err != nil {
			return err
		}
		if !ok {
			return domain.ErrNotFound
		}
		if err := s.record(ctx, a, "pos.product.delete", "pos_product", id.String(), withRemote(map[string]any{}, acc)); err != nil {
			return err
		}
		return s.publish(ctx, shop, "catalog", nil)
	})
}

// SetSoldOut は品切れ・販売中を切り替える（担当・店長・委員会。21-FR-12）。
// 在庫を数える商品で残数が0のときは、販売中に戻せない（先に残数を足す）。
func (s *Service) SetSoldOut(ctx context.Context, a Actor, shop, id uuid.UUID, soldOut bool) (*Product, error) {
	var out *Product
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		if _, err := s.need(ctx, a, shop, canOperate); err != nil {
			return err
		}
		p, err := s.Store.ProductForUpdate(ctx, shop, id)
		if err != nil {
			return err
		}
		if !soldOut && p.Stock != nil && *p.Stock == 0 {
			return domain.ErrStockShort
		}
		if p.SoldOut != soldOut {
			p.SoldOut = soldOut
			p.Version++
			p.UpdatedAt = s.Clock.Now()
			if err := s.Store.UpdateProduct(ctx, *p); err != nil {
				return err
			}
			if err := s.publishProduct(ctx, p); err != nil {
				return err
			}
		}
		out = p
		return nil
	})
	return out, err
}

// AdjustStock は残数を手で増減する（担当・店長・委員会。21-FR-13）。
// 0 になれば品切れに、0 から増えれば販売中に戻す。
func (s *Service) AdjustStock(ctx context.Context, a Actor, shop, id uuid.UUID, delta int, reason domain.StockReason) (*Product, error) {
	if err := domain.CheckManualAdjust(reason, delta); err != nil {
		return nil, err
	}
	var out *Product
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		if _, err := s.need(ctx, a, shop, canOperate); err != nil {
			return err
		}
		p, err := s.Store.ProductForUpdate(ctx, shop, id)
		if err != nil {
			return err
		}
		prev := *orZero(p.Stock)
		next, soldOut, err := domain.ApplyStock(p.Stock, delta)
		if err != nil {
			return err
		}
		p.Stock = &next
		if soldOut {
			p.SoldOut = true
		} else if prev == 0 && p.SoldOut {
			p.SoldOut = false
		}
		p.Version++
		now := s.Clock.Now()
		p.UpdatedAt = now
		if err := s.Store.UpdateProduct(ctx, *p); err != nil {
			return err
		}
		out = p
		if err := s.Store.InsertStockLog(ctx, StockLog{ID: s.IDs.New(), ProductID: id, Delta: delta, Stock: next,
			Reason: reason, Actor: a.ref(), At: now}); err != nil {
			return err
		}
		return s.publishProduct(ctx, p)
	})
	return out, err
}

// ListStockLogs は在庫の増減の記録（新しい順）。
func (s *Service) ListStockLogs(ctx context.Context, a Actor, shop, id uuid.UUID) ([]StockLog, error) {
	if _, err := s.access(ctx, a, shop); err != nil {
		return nil, err
	}
	if _, err := s.Store.ProductForUpdate(ctx, shop, id); err != nil {
		return nil, err
	}
	return s.Store.StockLogs(ctx, id, 100)
}

func orZero(p *int) *int {
	if p == nil {
		z := 0
		return &z
	}
	return p
}
