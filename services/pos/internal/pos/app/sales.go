package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// ProductSales は1商品の1日の販売数と売上。
type ProductSales struct {
	ProductID uuid.UUID
	Name      string
	Qty       int
	Sales     int
}

// DailySales は店舗の1日の集計（21-FR-60）。本格的な会計はせず、日ごと・商品ごとの販売数と総売上高だけを出す。
// 支払いはアプリの外で扱うので、売上は取り消していない注文の金額（メニューの価格）から数える（21-FR-34）。
// 商品ごとの売上の和は総売上高に等しい。
type DailySales struct {
	Day      time.Time
	Total    int
	Orders   int
	Products []ProductSales
}

// ShopSummary は委員会の一覧の1行（21-FR-70・73）。
type ShopSummary struct {
	Shop         Shop
	Queue        int // 受け渡し前の注文
	SoldOutCount int
	Total        int
	Orders       int
}

// SalesStore は集計の読み出し（Store に含める）。
type SalesStore interface {
	DailySales(ctx context.Context, shop uuid.UUID, day time.Time) (*DailySales, error)
	Overview(ctx context.Context, day time.Time) ([]ShopSummary, error)
	SalesRangeStore
}

// Sales は店舗の1日の集計を返す（店長・委員会）。day が零なら今日。
func (s *Service) Sales(ctx context.Context, a Actor, shop uuid.UUID, day time.Time) (*DailySales, error) {
	if _, err := s.need(ctx, a, shop, canManage); err != nil {
		return nil, err
	}
	if day.IsZero() {
		day = domain.BusinessDay(s.Clock.Now())
	}
	return s.Store.DailySales(ctx, shop, day)
}

// Overview は全店舗の一覧と1日の総売上高（委員会）。
func (s *Service) Overview(ctx context.Context, a Actor, day time.Time) ([]ShopSummary, error) {
	if !a.Committee {
		return nil, domain.ErrForbidden
	}
	if day.IsZero() {
		day = domain.BusinessDay(s.Clock.Now())
	}
	return s.Store.Overview(ctx, day)
}

// DayRange は営業日の範囲。零の値は端を決めない（From が零なら最初から、To が零なら最後まで）。
type DayRange struct {
	From time.Time
	To   time.Time
}

// DayProductSales は営業日・商品ごとの販売数と売上（21-FR-62）。
type DayProductSales struct {
	Day       time.Time
	ProductID uuid.UUID
	Name      string
	Qty       int
	Sales     int
}

// DayTotal は営業日の注文数と総売上高（店舗の1日の合計）。
type DayTotal struct {
	Day    time.Time
	Orders int
	Total  int
}

// ShopDaySales は営業日・店舗ごとの注文数と売上（21-FR-73）。注文がない日の店舗は含めない。
type ShopDaySales struct {
	Day    time.Time
	ShopID uuid.UUID
	Name   string
	Orders int
	Sales  int
}

// ShopSalesReport は店舗の期間の集計（CSV の材料）。商品の行は営業日の順、合計は営業日の順。
type ShopSalesReport struct {
	Products []DayProductSales
	Totals   []DayTotal
}

// DaySales は営業日の全店舗の集計（21-FR-73）。
type DaySales struct {
	Day         time.Time
	Shops       []ShopDaySales
	TotalOrders int
	TotalSales  int
}

// SalesRangeStore は期間の集計の読み出し（SalesStore に含める）。売上は取り消していない注文だけ（21-FR-34）。
type SalesRangeStore interface {
	ShopDayProducts(ctx context.Context, shop uuid.UUID, r DayRange) ([]DayProductSales, error)
	ShopDayTotals(ctx context.Context, shop uuid.UUID, r DayRange) ([]DayTotal, error)
	ShopDays(ctx context.Context, r DayRange) ([]ShopDaySales, error)
}

// checkRange は範囲の端が逆でないかを確かめる。
func checkRange(r DayRange) error {
	if !r.From.IsZero() && !r.To.IsZero() && r.From.After(r.To) {
		return domain.ErrInvalid
	}
	return nil
}

// SalesReport は店舗の期間の営業日・商品ごとの集計と、営業日ごとの合計を返す（店長・委員会。21-FR-62）。
func (s *Service) SalesReport(ctx context.Context, a Actor, shop uuid.UUID, r DayRange) (*ShopSalesReport, error) {
	if _, err := s.need(ctx, a, shop, canManage); err != nil {
		return nil, err
	}
	if err := checkRange(r); err != nil {
		return nil, err
	}
	ps, err := s.Store.ShopDayProducts(ctx, shop, r)
	if err != nil {
		return nil, err
	}
	ts, err := s.Store.ShopDayTotals(ctx, shop, r)
	if err != nil {
		return nil, err
	}
	return &ShopSalesReport{Products: ps, Totals: ts}, nil
}

// AllSales は期間の営業日ごとの、店舗別の注文数と売上・全店舗の合計（委員会。21-FR-73）。
// 営業日の順。注文のない営業日は出さない。
func (s *Service) AllSales(ctx context.Context, a Actor, r DayRange) ([]DaySales, error) {
	if !a.Committee {
		return nil, domain.ErrForbidden
	}
	if err := checkRange(r); err != nil {
		return nil, err
	}
	rows, err := s.Store.ShopDays(ctx, r)
	if err != nil {
		return nil, err
	}
	return groupDays(rows), nil
}

// groupDays は店舗ごとの行を営業日ごとにまとめ、合計を足す。行は営業日の順に並んでいること。
func groupDays(rows []ShopDaySales) []DaySales {
	out := []DaySales{}
	for _, row := range rows {
		if n := len(out); n == 0 || !out[n-1].Day.Equal(row.Day) {
			out = append(out, DaySales{Day: row.Day, Shops: []ShopDaySales{}})
		}
		d := &out[len(out)-1]
		d.Shops = append(d.Shops, row)
		d.TotalOrders += row.Orders
		d.TotalSales += row.Sales
	}
	return out
}
