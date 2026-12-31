package pg

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/pos/internal/pos/app"
	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

type menu struct{ yakisoba, drink, frank *app.Product }

func openShop(t *testing.T, f *fixture) menu {
	t.Helper()
	ctx := context.Background()
	if _, err := f.svc.UpdateShop(ctx, f.manager, f.shop.ID, 1, app.ShopPatch{Status: ptr(domain.ShopOpen)}); err != nil {
		t.Fatal(err)
	}
	var m menu
	var err error
	if m.yakisoba, err = f.svc.CreateProduct(ctx, f.manager, f.shop.ID, app.ProductInput{Name: ptr("焼きそば"), Price: ptr(300)}); err != nil {
		t.Fatal(err)
	}
	m.drink, _ = f.svc.CreateProduct(ctx, f.manager, f.shop.ID, app.ProductInput{Name: ptr("お茶"), Price: ptr(100), NeedsKitchen: ptr(false)})
	m.frank, _ = f.svc.CreateProduct(ctx, f.manager, f.shop.ID, app.ProductInput{Name: ptr("フランク"), Price: ptr(200), Stock: ptr(3)})
	return m
}

func newID() uuid.UUID { return uuid.Must(uuid.NewV7()) }

func TestRegisterOrderFlow(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	m := openShop(t, f)

	// 3品を注文する → 合計、受付、番号1
	in := app.NewOrder{ID: newID(), Lines: []app.LineInput{
		{ProductID: m.yakisoba.ID, Qty: 1}, {ProductID: m.drink.ID, Qty: 2}, {ProductID: m.yakisoba.ID, Qty: 1}}}
	o, created, err := f.svc.CreateOrder(ctx, f.staff, f.shop.ID, in)
	if err != nil || !created {
		t.Fatalf("注文: %v", err)
	}
	if o.Total != 800 || o.Number != 1 || o.Kitchen != domain.KitchenReceived || len(o.Items) != 2 || o.Items[0].Qty != 2 ||
		o.Items[0].UnitPrice != 300 {
		t.Fatalf("注文の中身: %+v", o)
	}
	// 同じ ID の再送は同じ注文（21-FR-25）
	again, created, err := f.svc.CreateOrder(ctx, f.staff, f.shop.ID, in)
	if err != nil || created || again.ID != o.ID || again.Number != 1 {
		t.Fatalf("再送: %+v %v %v", again, created, err)
	}
	// ほかの店舗で同じ ID は使えない
	other, _ := f.svc.CreateShop(ctx, f.committee, app.NewShop{Code: "other", Name: "ほか"})
	_ = f.svc.PutMember(ctx, f.committee, other.ID, f.staff.Person, domain.RoleStaff)
	if _, _, err := f.svc.CreateOrder(ctx, f.staff, other.ID, in); !errors.Is(err, domain.ErrIDReused) {
		t.Errorf("ほかの店舗の ID: %v", err)
	}

	// キッチン: 明細ごとの「できた」で、できあがり → 受け渡し
	k, _ := f.svc.ListOrders(ctx, f.staff, f.shop.ID, app.OrderFilter{View: app.ViewKitchen})
	if len(k) != 1 || len(k[0].Items) != 2 {
		t.Fatalf("キッチン: %+v", k)
	}
	if _, err := f.svc.MarkItem(ctx, f.staff, f.shop.ID, o.ID, o.Items[1].ID, true); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("調理なしの明細: %v", err)
	}
	o, err = f.svc.MarkItem(ctx, f.staff, f.shop.ID, o.ID, o.Items[0].ID, true)
	if err != nil || o.Kitchen != domain.KitchenReady || o.ReadyAt == nil {
		t.Fatalf("できあがり: %+v %v", o, err)
	}
	o, err = f.svc.Advance(ctx, f.staff, f.shop.ID, o.ID, domain.KitchenServed)
	if err != nil || o.Kitchen != domain.KitchenServed || o.ServedAt == nil {
		t.Fatalf("受け渡し: %+v %v", o, err)
	}
	// 戻す（押し間違い）
	o, err = f.svc.Advance(ctx, f.staff, f.shop.ID, o.ID, "")
	if err != nil || o.Kitchen != domain.KitchenReady || o.ServedAt != nil {
		t.Fatalf("戻す: %+v %v", o, err)
	}
	_, evs, err := f.svc.GetOrder(ctx, f.manager, f.shop.ID, o.ID)
	kinds := []string{}
	for _, e := range evs {
		kinds = append(kinds, e.Kind)
	}
	want := []string{"created", "item_done", "ready", "served", "reverted"}
	if err != nil || len(kinds) != len(want) {
		t.Fatalf("進みの記録: %v %v", kinds, err)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("進みの記録: %v", kinds)
		}
	}
	if evs[0].Actor != "person:"+f.staff.Person.String() {
		t.Errorf("記録の人: %s", evs[0].Actor)
	}
}

func TestNoKitchenAndHistory(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	m := openShop(t, f)

	// 調理なしの注文は、すぐにできあがり。即時の完了の店なら受け渡し済み
	d, _, err := f.svc.CreateOrder(ctx, f.staff, f.shop.ID, app.NewOrder{ID: newID(), Lines: []app.LineInput{{ProductID: m.drink.ID, Qty: 1}}})
	if err != nil || d.Kitchen != domain.KitchenReady || d.ReadyAt == nil {
		t.Fatalf("調理なし: %+v %v", d, err)
	}
	sh, _ := f.svc.GetShop(ctx, f.manager, f.shop.ID)
	if _, err := f.svc.UpdateShop(ctx, f.manager, f.shop.ID, sh.Version, app.ShopPatch{Settings: &app.Settings{AutoServeNoKitchen: true}}); err != nil {
		t.Fatal(err)
	}
	d, _, err = f.svc.CreateOrder(ctx, f.staff, f.shop.ID, app.NewOrder{ID: newID(), Lines: []app.LineInput{{ProductID: m.drink.ID, Qty: 1}}})
	if err != nil || d.Kitchen != domain.KitchenServed || d.Number != 2 {
		t.Fatalf("調理なしの即時の完了: %+v %v", d, err)
	}
	// 休止中は注文できない
	sh, _ = f.svc.GetShop(ctx, f.manager, f.shop.ID)
	_, _ = f.svc.UpdateShop(ctx, f.manager, f.shop.ID, sh.Version, app.ShopPatch{Status: ptr(domain.ShopPaused)})
	if _, _, err := f.svc.CreateOrder(ctx, f.staff, f.shop.ID, app.NewOrder{ID: newID(), Lines: []app.LineInput{{ProductID: m.drink.ID, Qty: 1}}}); !errors.Is(err, domain.ErrShopClosed) {
		t.Errorf("休止中: %v", err)
	}
	h, _ := f.svc.ListOrders(ctx, f.staff, f.shop.ID, app.OrderFilter{View: app.ViewHistory})
	if len(h) != 2 || h[0].Number != 2 {
		t.Errorf("履歴（新しい順）: %+v", h)
	}
	h, _ = f.svc.ListOrders(ctx, f.staff, f.shop.ID, app.OrderFilter{View: app.ViewHistory, Before: 2})
	if len(h) != 1 || h[0].Number != 1 {
		t.Errorf("履歴のカーソル: %+v", h)
	}
	if _, err := f.svc.ListOrders(ctx, f.staff, f.shop.ID, app.OrderFilter{View: "unpaid"}); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("ない一覧: %v", err)
	}
}

func TestStockOrderCancel(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	m := openShop(t, f)

	// 残数3: 2個 → 残り1、2個は在庫切れで通らない
	o, _, err := f.svc.CreateOrder(ctx, f.staff, f.shop.ID, app.NewOrder{ID: newID(), Lines: []app.LineInput{{ProductID: m.frank.ID, Qty: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.CreateOrder(ctx, f.staff, f.shop.ID, app.NewOrder{ID: newID(), Lines: []app.LineInput{{ProductID: m.frank.ID, Qty: 2}}}); !errors.Is(err, domain.ErrSoldOut) {
		t.Errorf("在庫が足りない: %v", err)
	}
	last, _, err := f.svc.CreateOrder(ctx, f.staff, f.shop.ID, app.NewOrder{ID: newID(), Lines: []app.LineInput{{ProductID: m.frank.ID, Qty: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	stockOf := func() (int, bool) {
		c, _ := f.svc.GetCatalog(ctx, f.staff, f.shop.ID)
		for _, p := range c.Products {
			if p.ID == m.frank.ID {
				return *p.Stock, p.SoldOut
			}
		}
		return -1, false
	}
	if n, so := stockOf(); n != 0 || !so {
		t.Fatalf("0 で品切れ: %d %v", n, so)
	}
	// 受け渡し前の注文は担当が取り消せ、在庫が戻って販売中に戻る
	if _, err := f.svc.CancelOrder(ctx, f.staff, f.shop.ID, last.ID, ""); err != nil {
		t.Fatal(err)
	}
	if n, so := stockOf(); n != 1 || so {
		t.Fatalf("取り消しで在庫が戻る: %d %v", n, so)
	}
	if _, err := f.svc.Advance(ctx, f.staff, f.shop.ID, last.ID, domain.KitchenCooking); !errors.Is(err, domain.ErrTransition) {
		t.Errorf("取り消した注文を進める: %v", err)
	}
	// 受け渡し済みの取り消しは店長だけ・理由必須で、操作履歴に残る
	if _, err := f.svc.Advance(ctx, f.staff, f.shop.ID, o.ID, domain.KitchenServed); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CancelOrder(ctx, f.staff, f.shop.ID, o.ID, "x"); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("担当の取り消し: %v", err)
	}
	// 受け渡し済みの取り消しは、再認証を済ませた店長だけ（21-FR-24・92）
	if _, err := f.svc.CancelOrder(ctx, f.manager, f.shop.ID, o.ID, "打ち間違い"); !errors.Is(err, domain.ErrStepUp) {
		t.Errorf("再認証なし: %v", err)
	}
	mgr := f.manager
	mgr.StepUp = true
	if _, err := f.svc.CancelOrder(ctx, mgr, f.shop.ID, o.ID, " "); !errors.Is(err, domain.ErrReasonNeeded) {
		t.Errorf("理由なし: %v", err)
	}
	o, err = f.svc.CancelOrder(ctx, mgr, f.shop.ID, o.ID, "打ち間違い")
	if err != nil || o.Kitchen != domain.KitchenCancelled || o.CancelledAt == nil {
		t.Fatalf("店長の取り消し: %+v %v", o, err)
	}
	if n, _ := stockOf(); n != 3 {
		t.Errorf("在庫が戻る: %d", n)
	}
	var n int
	_ = f.pool.QueryRow(ctx, `SELECT count(*) FROM audit_event WHERE action = 'pos.order.cancel-served'`).Scan(&n)
	if n != 1 {
		t.Errorf("受け渡し済みの取り消しの操作履歴: %d", n)
	}
	// 注文のある商品は消せない（隠す）
	if err := f.svc.DeleteProduct(ctx, f.manager, f.shop.ID, m.frank.ID); !errors.Is(err, domain.ErrInUse) {
		t.Errorf("注文のある商品の削除: %v", err)
	}
	// 担当でない人は注文を見られない
	if _, _, err := f.svc.GetOrder(ctx, f.outsider, f.shop.ID, o.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("担当でない人: %v", err)
	}
}

// 2台のレジから残り1個に同時に注文すると、片方だけが通る（SPEC-21 §10）。番号も重ならない。
func TestConcurrentOrders(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	m := openShop(t, f)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, sold := 0, 0
	numbers := map[int]bool{}
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			o, _, err := f.svc.CreateOrder(ctx, f.staff, f.shop.ID, app.NewOrder{ID: newID(),
				Lines: []app.LineInput{{ProductID: m.yakisoba.ID, Qty: 1}, {ProductID: m.frank.ID, Qty: 1}}})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
				numbers[o.Number] = true
			case errors.Is(err, domain.ErrSoldOut):
				sold++
			default:
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if ok != 3 || sold != 5 || len(numbers) != 3 {
		t.Errorf("成功 %d・品切れ %d・番号 %v", ok, sold, numbers)
	}
}
