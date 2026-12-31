package pg

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/pos/internal/pos/app"
	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

func recv(t *testing.T, s *Sub, kind string) app.Event {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-s.C:
			if ev.Kind == kind {
				return ev
			}
		case <-deadline:
			t.Fatalf("%s が届かない", kind)
		}
	}
}

// 変更はコミットのときに LISTEN/NOTIFY で購読者に届き、ロールバックした変更は届かない（21-NFR-02）。
func TestHubDeliversCommittedEvents(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	m := openShop(t, f)
	hub := &Hub{Pool: f.pool, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	t.Cleanup(hub.Close)
	shopSub, err := hub.Subscribe(f.staff.Person, f.shop.ID)
	if err != nil {
		t.Fatal(err)
	}
	allSub, _ := hub.Subscribe(f.committee.Person, uuid.Nil)
	other, _ := f.svc.CreateShop(ctx, f.committee, app.NewShop{Code: "other", Name: "ほか"})
	otherSub, _ := hub.Subscribe(f.staff.Person, other.ID)
	time.Sleep(300 * time.Millisecond) // LISTEN が始まるのを待つ

	// 品切れの切り替え → product
	if _, err := f.svc.SetSoldOut(ctx, f.staff, f.shop.ID, m.yakisoba.ID, true); err != nil {
		t.Fatal(err)
	}
	ev := recv(t, shopSub, "product")
	if ev.Data["id"] != m.yakisoba.ID.String() || ev.Data["soldOut"] != true || ev.ID == 0 {
		t.Fatalf("品切れの通知: %+v", ev)
	}
	if ev := recv(t, allSub, "product"); ev.ShopID != f.shop.ID {
		t.Fatalf("全店舗の購読: %+v", ev)
	}
	// 失敗した注文（品切れ）はロールバックされ、通知も出ない。次の注文の通知が先に届く
	if _, _, err := f.svc.CreateOrder(ctx, f.staff, f.shop.ID, app.NewOrder{ID: newID(), Lines: []app.LineInput{{ProductID: m.yakisoba.ID, Qty: 1}}}); !errors.Is(err, domain.ErrSoldOut) {
		t.Fatalf("品切れ: %v", err)
	}
	o, _, err := f.svc.CreateOrder(ctx, f.staff, f.shop.ID, app.NewOrder{ID: newID(), Lines: []app.LineInput{{ProductID: m.frank.ID, Qty: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	// 在庫を数える商品は、注文で product も届く
	pe := recv(t, shopSub, "product")
	if pe.Data["stock"] != float64(2) {
		t.Fatalf("在庫の通知: %+v", pe)
	}
	oe := recv(t, shopSub, "order")
	if oe.Data["id"] != o.ID.String() || oe.Data["kitchen"] != "received" || oe.Data["number"] != float64(1) {
		t.Fatalf("注文の通知: %+v", oe)
	}
	// ほかの店舗の購読には届かない
	select {
	case ev := <-otherSub.C:
		t.Fatalf("ほかの店舗に届いた: %+v", ev)
	default:
	}
	// 再接続の取りこぼし: Last-Event-ID より後を古い順に
	evs, truncated, err := f.svc.Replay(ctx, f.shop.ID, ev.ID)
	if err != nil || truncated || len(evs) != 2 || evs[0].Kind != "product" || evs[1].Kind != "order" {
		t.Fatalf("取りこぼし: %+v %v %v", evs, truncated, err)
	}
	// 1人あたりの接続数の上限
	for range MaxStreamsPerPerson - 2 {
		if _, err := hub.Subscribe(f.staff.Person, f.shop.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := hub.Subscribe(f.staff.Person, f.shop.ID); !errors.Is(err, ErrTooMany) {
		t.Errorf("接続数の上限: %v", err)
	}
	hub.Unsubscribe(shopSub)
	if _, err := hub.Subscribe(f.staff.Person, f.shop.ID); err != nil {
		t.Errorf("外したら接続できる: %v", err)
	}
	// 停止で全購読が外れる
	hub.Close()
	select {
	case <-allSub.Gone:
	case <-time.After(time.Second):
		t.Fatal("停止で外れない")
	}
	// 古い通知の消去
	f.svc.Clock = fakeAt(f.svc.Clock.Now().Add(48 * time.Hour))
	if err := f.svc.CleanupEvents(ctx); err != nil {
		t.Fatal(err)
	}
	if evs, _, _ := f.svc.Replay(ctx, f.shop.ID, 0); len(evs) != 0 {
		t.Errorf("1日より古い通知が残る: %d", len(evs))
	}
}

func TestDailySalesAndOverview(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	m := openShop(t, f)
	order := func(lines ...app.LineInput) *app.Order {
		o, _, err := f.svc.CreateOrder(ctx, f.staff, f.shop.ID, app.NewOrder{ID: newID(), Lines: lines})
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	order(app.LineInput{ProductID: m.yakisoba.ID, Qty: 2}, app.LineInput{ProductID: m.drink.ID, Qty: 1}) // 700
	order(app.LineInput{ProductID: m.yakisoba.ID, Qty: 1})                                               // 300
	c := order(app.LineInput{ProductID: m.frank.ID, Qty: 1})                                             // 取り消す
	if _, err := f.svc.CancelOrder(ctx, f.staff, f.shop.ID, c.ID, ""); err != nil {
		t.Fatal(err)
	}
	// 価格を変えても、過去の注文の売上は変わらない
	_, _ = f.svc.UpdateProduct(ctx, f.manager, f.shop.ID, m.yakisoba.ID, 1, app.ProductInput{Price: ptr(500)})

	if _, err := f.svc.Sales(ctx, f.staff, f.shop.ID, time.Time{}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("担当は集計を見られない: %v", err)
	}
	ds, err := f.svc.Sales(ctx, f.manager, f.shop.ID, time.Time{})
	if err != nil || ds.Total != 1000 || ds.Orders != 2 || len(ds.Products) != 2 {
		t.Fatalf("集計: %+v %v", ds, err)
	}
	sum := 0
	for _, p := range ds.Products {
		sum += p.Sales
	}
	if sum != ds.Total || ds.Products[0].Name != "焼きそば" || ds.Products[0].Qty != 3 || ds.Products[0].Sales != 900 {
		t.Fatalf("商品ごと: %+v", ds.Products)
	}
	// ほかの日は空
	if ds, _ := f.svc.Sales(ctx, f.manager, f.shop.ID, ds.Day.AddDate(0, 0, 1)); ds.Total != 0 || len(ds.Products) != 0 {
		t.Errorf("翌日: %+v", ds)
	}
	// 委員会の一覧
	if _, err := f.svc.Overview(ctx, f.manager, time.Time{}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("店長は一覧を見られない: %v", err)
	}
	ov, err := f.svc.Overview(ctx, f.committee, time.Time{})
	if err != nil || len(ov) != 1 || ov[0].Total != 1000 || ov[0].Orders != 2 || ov[0].Queue != 2 || ov[0].SoldOutCount != 0 {
		t.Fatalf("委員会の一覧: %+v %v", ov, err)
	}
}
