package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// SignageItem は売れた商品の数（21-FR-63）。サイネージには金額を出さない。
type SignageItem struct {
	ProductID uuid.UUID
	Name      string
	Qty       int
}

// Signage は今日（営業日）の売れた数。
type Signage struct {
	Day   time.Time
	Items []SignageItem
}

// Signage は、サイネージの端末の店舗の今日の売れた数を返す（21-FR-63）。
// サイネージの用途の端末だけ使える。販売の集計と同じく取り消していない注文から数える（21-FR-34）。
func (s *Service) Signage(ctx context.Context, d *DeviceRef) (*Signage, error) {
	if d == nil || d.Purpose != domain.PurposeSignage {
		return nil, domain.ErrForbidden
	}
	day := domain.BusinessDay(s.Clock.Now())
	ds, err := s.Store.DailySales(ctx, d.ShopID, day)
	if err != nil {
		return nil, err
	}
	out := &Signage{Day: day, Items: []SignageItem{}}
	for _, p := range ds.Products {
		if p.Qty > 0 {
			out.Items = append(out.Items, SignageItem{ProductID: p.ProductID, Name: p.Name, Qty: p.Qty})
		}
	}
	return out, nil
}
