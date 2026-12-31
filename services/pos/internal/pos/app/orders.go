package app

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// OrderItem は注文の明細。
type OrderItem struct {
	ID           uuid.UUID
	Line         int
	ProductID    uuid.UUID
	Name         string
	UnitPrice    int
	Qty          int
	NeedsKitchen bool
	DoneAt       *time.Time
}

// Order は注文。
type Order struct {
	ID          uuid.UUID
	ShopID      uuid.UUID
	BusinessDay time.Time
	Seq         int
	Number      int
	Source      domain.Source
	Kitchen     domain.KitchenStatus
	Total       int
	Actor       string
	Items       []OrderItem
	CreatedAt   time.Time
	ReadyAt     *time.Time
	ServedAt    *time.Time
	CancelledAt *time.Time
	// モバイルの注文だけ。来場者の秘密のトークンと端末のハッシュ（SHA-256）
	TokenHash  []byte
	DeviceHash []byte
}

// OrderEvent は注文の進みの記録（21-FR-33）。
type OrderEvent struct {
	Kind   string
	Actor  string
	Detail map[string]any
	At     time.Time
}

// OrderView は一覧の種類。
type OrderView string

const (
	ViewKitchen OrderView = "kitchen" // 受け渡し前（古い順）
	ViewHistory OrderView = "history" // 営業日の全部（新しい順）
)

// OrderFilter は一覧の条件。
type OrderFilter struct {
	View   OrderView
	Status domain.KitchenStatus // 調理の状態で絞る（空なら絞らない。21-FR-26）
	Day    time.Time            // history の営業日
	Before int                  // history のカーソル（この seq より前）
	Limit  int
}

// OrderStore は注文の永続化（Store に含める）。
type OrderStore interface {
	// Order は注文を明細・会計つきで返す。forUpdate ならトランザクションの中で行をロックする。
	Order(ctx context.Context, shop, id uuid.UUID, forUpdate bool) (*Order, error)
	// OrderShop は注文の ID が使われていれば、その店舗を返す（冪等の確認）。
	OrderShop(ctx context.Context, id uuid.UUID) (uuid.UUID, bool, error)
	NextSeq(ctx context.Context, shop uuid.UUID, day time.Time) (int, error)
	// InsertOrder は注文と明細を入れる。ID の重複は ErrIDReused。
	InsertOrder(ctx context.Context, o Order) error
	UpdateOrder(ctx context.Context, o Order) error
	SetItemDone(ctx context.Context, order, item uuid.UUID, at *time.Time) error
	InsertOrderEvent(ctx context.Context, order uuid.UUID, e OrderEvent) error
	OrderEvents(ctx context.Context, order uuid.UUID) ([]OrderEvent, error)
	Orders(ctx context.Context, shop uuid.UUID, f OrderFilter) ([]Order, error)
	ProductsForUpdate(ctx context.Context, shop uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]*Product, error)
}

// LineInput は注文の明細の入力。
type LineInput struct {
	ProductID uuid.UUID
	Qty       int
}

// NewOrder はレジの注文の入力（21-FR-20〜25）。支払いはアプリの外で扱う。
type NewOrder struct {
	ID    uuid.UUID // 端末で作る（冪等）
	Lines []LineInput
}

// CreateOrder はレジで注文を確定する。同じ ID の再送は同じ注文を返す（created=false）。
func (s *Service) CreateOrder(ctx context.Context, a Actor, shop uuid.UUID, in NewOrder) (o *Order, created bool, err error) {
	if in.ID == uuid.Nil || len(in.Lines) == 0 || len(in.Lines) > domain.MaxLinesPerOrd {
		return nil, false, domain.ErrInvalid
	}
	if _, err := s.need(ctx, a, shop, canOperate); err != nil {
		return nil, false, err
	}
	if prev, err := s.replay(ctx, shop, in.ID); prev != nil || err != nil {
		return prev, false, err
	}
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		var err error
		o, err = s.placeOrder(ctx, shop, in, place{src: domain.SourceRegister, actor: a.ref()})
		return err
	})
	if errors.Is(err, domain.ErrIDReused) {
		// 同じ ID を同時に送った。先に入ったほうを返す
		prev, rerr := s.replay(ctx, shop, in.ID)
		if prev != nil || rerr != nil {
			return prev, false, rerr
		}
	}
	if err != nil {
		return nil, false, err
	}
	return o, true, nil
}

func (s *Service) replay(ctx context.Context, shop, id uuid.UUID) (*Order, error) {
	owner, ok, err := s.Store.OrderShop(ctx, id)
	if err != nil || !ok {
		return nil, err
	}
	if owner != shop {
		return nil, domain.ErrIDReused
	}
	return s.Store.Order(ctx, shop, id, false)
}

// place は注文の作り方（経路ごとの違い）。
type place struct {
	src   domain.Source
	actor string
	// check は店舗の行をロックしたあとの追加の確認（モバイルの受付・端末の上限）
	check             func(ctx context.Context, sh *Shop, day time.Time) error
	token, deviceHash []byte
}

// placeOrder は注文を作る（トランザクションの中で呼ぶ）。店舗の行をロックして番号を振り、在庫を減らす。
func (s *Service) placeOrder(ctx context.Context, shop uuid.UUID, in NewOrder, pl place) (*Order, error) {
	src, actor := pl.src, pl.actor
	sh, err := s.Store.ShopForUpdate(ctx, shop)
	if err != nil {
		return nil, err
	}
	if sh.Status == domain.ShopPaused || sh.Status == domain.ShopClosed {
		return nil, domain.ErrShopClosed
	}
	if pl.check != nil {
		if err := pl.check(ctx, sh, domain.BusinessDay(s.Clock.Now())); err != nil {
			return nil, err
		}
	}
	// 同じ商品の行はまとめる。ロックは ID の順に取る（デッドロックを避ける）
	qty := map[uuid.UUID]int{}
	order := []uuid.UUID{}
	for _, l := range in.Lines {
		if l.Qty < 1 || l.Qty > domain.MaxQtyPerItem {
			return nil, domain.ErrInvalid
		}
		if _, ok := qty[l.ProductID]; !ok {
			order = append(order, l.ProductID)
		}
		qty[l.ProductID] += l.Qty
		if qty[l.ProductID] > domain.MaxQtyPerItem {
			return nil, domain.ErrInvalid
		}
	}
	if src == domain.SourceMobile {
		m := map[string]int{}
		for id, n := range qty {
			m[id.String()] = n
		}
		if err := domain.CheckMobileQty(m); err != nil {
			return nil, err
		}
	}
	ids := append([]uuid.UUID(nil), order...)
	sort.Slice(ids, func(i, j int) bool { return strings.Compare(ids[i].String(), ids[j].String()) < 0 })
	products, err := s.Store.ProductsForUpdate(ctx, shop, ids)
	if err != nil {
		return nil, err
	}
	now := s.Clock.Now()
	o := &Order{ID: in.ID, ShopID: shop, BusinessDay: domain.BusinessDay(now), Source: src, Actor: actor, CreatedAt: now,
		TokenHash: pl.token, DeviceHash: pl.deviceHash}
	var dl []domain.Line
	for i, pid := range order {
		p, ok := products[pid]
		if !ok || !p.Visible || (src == domain.SourceMobile && !p.Mobile) {
			return nil, domain.ErrInvalid
		}
		if p.SoldOut {
			return nil, domain.ErrSoldOut
		}
		n := qty[pid]
		if p.Stock != nil {
			next, soldOut, err := domain.ApplyStock(p.Stock, -n)
			if errors.Is(err, domain.ErrStockShort) {
				return nil, domain.ErrSoldOut
			}
			if err != nil {
				return nil, err
			}
			p.Stock, p.SoldOut = &next, soldOut
			p.Version++
			p.UpdatedAt = now
			if err := s.Store.UpdateProduct(ctx, *p); err != nil {
				return nil, err
			}
			oid := o.ID
			if err := s.Store.InsertStockLog(ctx, StockLog{ID: s.IDs.New(), ProductID: pid, Delta: -n, Stock: next,
				Reason: domain.StockOrder, OrderID: &oid, Actor: actor, At: now}); err != nil {
				return nil, err
			}
			if err := s.publishProduct(ctx, p); err != nil {
				return nil, err
			}
		}
		o.Items = append(o.Items, OrderItem{ID: s.IDs.New(), Line: i + 1, ProductID: pid, Name: p.Name, UnitPrice: p.Price,
			Qty: n, NeedsKitchen: p.NeedsKitchen})
		dl = append(dl, domain.Line{Name: p.Name, UnitPrice: p.Price, Qty: n, NeedsKitchen: p.NeedsKitchen})
	}
	o.Total = domain.Total(dl)
	o.Kitchen = domain.InitialKitchen(dl, sh.Settings.AutoServeNoKitchen)
	if o.Kitchen == domain.KitchenReady || o.Kitchen == domain.KitchenServed {
		o.ReadyAt = &now
	}
	if o.Kitchen == domain.KitchenServed {
		o.ServedAt = &now
	}
	if o.Seq, err = s.Store.NextSeq(ctx, shop, o.BusinessDay); err != nil {
		return nil, err
	}
	o.Number = domain.CallNumber(o.Seq)
	if err := s.Store.InsertOrder(ctx, *o); err != nil {
		return nil, err
	}
	if err := s.Store.InsertOrderEvent(ctx, o.ID, OrderEvent{Kind: "created", Actor: actor, At: now,
		Detail: map[string]any{"source": string(src), "total": o.Total}}); err != nil {
		return nil, err
	}
	if o.Kitchen != domain.KitchenReceived {
		if err := s.Store.InsertOrderEvent(ctx, o.ID, OrderEvent{Kind: string(o.Kitchen), Actor: actor, At: now}); err != nil {
			return nil, err
		}
	}
	return o, s.publishOrder(ctx, o)
}

// GetOrder は注文と進みの記録を返す（担当）。
func (s *Service) GetOrder(ctx context.Context, a Actor, shop, id uuid.UUID) (*Order, []OrderEvent, error) {
	if _, err := s.access(ctx, a, shop); err != nil {
		return nil, nil, err
	}
	o, err := s.Store.Order(ctx, shop, id, false)
	if err != nil {
		return nil, nil, err
	}
	evs, err := s.Store.OrderEvents(ctx, id)
	return o, evs, err
}

// ListOrders は注文の一覧（キッチン・未会計・履歴）。
func (s *Service) ListOrders(ctx context.Context, a Actor, shop uuid.UUID, f OrderFilter) ([]Order, error) {
	if _, err := s.access(ctx, a, shop); err != nil {
		return nil, err
	}
	switch f.View {
	case ViewKitchen:
		f.Limit = 200
	case ViewHistory:
		if f.Limit < 1 || f.Limit > 100 {
			f.Limit = 50
		}
		if f.Day.IsZero() {
			f.Day = domain.BusinessDay(s.Clock.Now())
		}
	default:
		return nil, domain.ErrInvalid
	}
	if f.Status != "" && !validKitchenStatus(f.Status) {
		return nil, domain.ErrInvalid
	}
	return s.Store.Orders(ctx, shop, f)
}

// mutate は注文をロックして fn で変え、保存する。
func (s *Service) mutate(ctx context.Context, a Actor, shop, id uuid.UUID, ok func(domain.Access) bool,
	fn func(ctx context.Context, acc domain.Access, sh *Shop, o *Order, d *domain.Order, now time.Time) error) (*Order, error) {
	return s.apply(ctx, shop, id, func(ctx context.Context) (domain.Access, error) { return s.need(ctx, a, shop, ok) }, fn)
}

// apply は mutate の本体。auth はトランザクションの中で立場を確かめる（来場者の取り消しは確かめない）。
func (s *Service) apply(ctx context.Context, shop, id uuid.UUID, auth func(ctx context.Context) (domain.Access, error),
	fn func(ctx context.Context, acc domain.Access, sh *Shop, o *Order, d *domain.Order, now time.Time) error) (*Order, error) {
	var out *Order
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		acc, err := auth(ctx)
		if err != nil {
			return err
		}
		sh, err := s.Store.Shop(ctx, shop)
		if err != nil {
			return err
		}
		o, err := s.Store.Order(ctx, shop, id, true)
		if err != nil {
			return err
		}
		d := toDomain(o)
		before := o.Kitchen
		now := s.Clock.Now()
		if err := fn(ctx, acc, sh, o, d, now); err != nil {
			return err
		}
		o.Kitchen = d.Kitchen
		if err := s.Store.UpdateOrder(ctx, *o); err != nil {
			return err
		}
		out = o
		if before != domain.KitchenReady && o.Kitchen == domain.KitchenReady {
			if err := s.notifyReady(ctx, o); err != nil {
				return err
			}
		}
		return s.publishOrder(ctx, o)
	})
	return out, err
}

func toDomain(o *Order) *domain.Order {
	d := &domain.Order{Kitchen: o.Kitchen, Total: o.Total}
	for _, it := range o.Items {
		d.Lines = append(d.Lines, domain.Line{Name: it.Name, UnitPrice: it.UnitPrice, Qty: it.Qty,
			NeedsKitchen: it.NeedsKitchen, Done: it.DoneAt != nil})
	}
	return d
}

func stamp(o *Order, k domain.KitchenStatus, now time.Time) {
	switch k {
	case domain.KitchenReady:
		o.ReadyAt = &now
	case domain.KitchenServed:
		o.ServedAt = &now
	case domain.KitchenCancelled:
		o.CancelledAt = &now
	}
}

// Advance は調理の状態を進める（to）か、1つ戻す（to が空。21-FR-41）。
func (s *Service) Advance(ctx context.Context, a Actor, shop, id uuid.UUID, to domain.KitchenStatus) (*Order, error) {
	return s.mutate(ctx, a, shop, id, canOperate, func(ctx context.Context, _ domain.Access, _ *Shop, o *Order, d *domain.Order, now time.Time) error {
		kind := string(to)
		if to == "" {
			prev, err := d.Revert()
			if err != nil {
				return err
			}
			kind = "reverted"
			// 戻した先より後の時刻は消す
			if prev != domain.KitchenServed {
				o.ServedAt = nil
			}
			if prev == domain.KitchenReceived || prev == domain.KitchenCooking {
				o.ReadyAt = nil
			}
		} else {
			if err := d.Advance(to); err != nil {
				return err
			}
			if to == domain.KitchenServed && o.ReadyAt == nil {
				o.ReadyAt = &now
			}
			stamp(o, to, now)
		}
		return s.Store.InsertOrderEvent(ctx, id, OrderEvent{Kind: kind, Actor: a.ref(), At: now,
			Detail: map[string]any{"to": string(d.Kitchen)}})
	})
}

// MarkItem は明細に「できた」を付ける・外す。全部できたら、できあがりにする（21-FR-41）。
func (s *Service) MarkItem(ctx context.Context, a Actor, shop, id, item uuid.UUID, done bool) (*Order, error) {
	return s.mutate(ctx, a, shop, id, canOperate, func(ctx context.Context, _ domain.Access, _ *Shop, o *Order, d *domain.Order, now time.Time) error {
		idx := -1
		for i, it := range o.Items {
			if it.ID == item {
				idx = i
			}
		}
		if idx < 0 {
			return domain.ErrNotFound
		}
		ready, err := d.MarkLine(idx, done)
		if err != nil {
			return err
		}
		var at *time.Time
		if done {
			at = &now
		}
		o.Items[idx].DoneAt = at
		if err := s.Store.SetItemDone(ctx, id, item, at); err != nil {
			return err
		}
		kind := "item_done"
		if !done {
			kind = "item_undone"
		}
		if err := s.Store.InsertOrderEvent(ctx, id, OrderEvent{Kind: kind, Actor: a.ref(), At: now,
			Detail: map[string]any{"line": o.Items[idx].Line}}); err != nil {
			return err
		}
		if ready {
			o.ReadyAt = &now
			return s.Store.InsertOrderEvent(ctx, id, OrderEvent{Kind: "ready", Actor: a.ref(), At: now})
		}
		return nil
	})
}

// CancelOrder は注文を取り消し、在庫を戻す（21-FR-24）。受け渡し済みの取り消し（打ち間違いの訂正）は店長・理由必須で、
// 売上が変わるので操作履歴に残す。
func (s *Service) CancelOrder(ctx context.Context, a Actor, shop, id uuid.UUID, reason string) (*Order, error) {
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > 200 {
		return nil, domain.ErrInvalid
	}
	return s.mutate(ctx, a, shop, id, canOperate, func(ctx context.Context, acc domain.Access, _ *Shop, o *Order, d *domain.Order, now time.Time) error {
		// 受け渡し済みの取り消しは店長の操作で、重い操作なので直近の再認証が要る（21-FR-92）
		if o.Kitchen == domain.KitchenServed && acc.CanManage() && !a.StepUp {
			return domain.ErrStepUp
		}
		served, err := d.Cancel(acc.CanManage(), reason)
		if err != nil {
			return err
		}
		stamp(o, domain.KitchenCancelled, now)
		if err := s.restock(ctx, o, a.ref(), now); err != nil {
			return err
		}
		detail := map[string]any{}
		if reason != "" {
			detail["reason"] = reason
		}
		if err := s.Store.InsertOrderEvent(ctx, id, OrderEvent{Kind: "cancelled", Actor: a.ref(), At: now, Detail: detail}); err != nil {
			return err
		}
		if !served {
			return nil
		}
		return s.record(ctx, a, "pos.order.cancel-served", "pos_order", o.ID.String(),
			withRemote(map[string]any{"total": o.Total, "number": o.Number, "reason": reason}, acc))
	})
}

// restock は取り消した注文の在庫を戻す（数えている商品だけ）。
func (s *Service) restock(ctx context.Context, o *Order, actor string, now time.Time) error {
	ids := []uuid.UUID{}
	for _, it := range o.Items {
		ids = append(ids, it.ProductID)
	}
	sort.Slice(ids, func(i, j int) bool { return strings.Compare(ids[i].String(), ids[j].String()) < 0 })
	ps, err := s.Store.ProductsForUpdate(ctx, o.ShopID, ids)
	if err != nil {
		return err
	}
	for _, it := range o.Items {
		p, ok := ps[it.ProductID]
		if !ok || p.Stock == nil {
			continue
		}
		next, _, err := domain.ApplyStock(p.Stock, it.Qty)
		if err != nil {
			return err
		}
		if *p.Stock == 0 && p.SoldOut {
			p.SoldOut = false
		}
		p.Stock = &next
		p.Version++
		p.UpdatedAt = now
		if err := s.Store.UpdateProduct(ctx, *p); err != nil {
			return err
		}
		oid := o.ID
		if err := s.Store.InsertStockLog(ctx, StockLog{ID: s.IDs.New(), ProductID: p.ID, Delta: it.Qty, Stock: next,
			Reason: domain.StockCancel, OrderID: &oid, Actor: actor, At: now}); err != nil {
			return err
		}
		if err := s.publishProduct(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

// validKitchenStatus は調理の状態の値か（一覧の絞り込みに使う）。
func validKitchenStatus(k domain.KitchenStatus) bool {
	switch k {
	case domain.KitchenReceived, domain.KitchenCooking, domain.KitchenReady, domain.KitchenServed, domain.KitchenCancelled:
		return true
	}
	return false
}
