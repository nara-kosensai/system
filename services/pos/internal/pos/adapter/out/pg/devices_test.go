package pg

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/services/pos/internal/pos/app"
	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

func TestDevices(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	m := openShop(t, f)
	if _, _, err := f.svc.CreatePairing(ctx, f.staff, f.shop.ID, domain.PurposeRegister, "レジ1"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("担当はコードを出せない: %v", err)
	}
	code, exp, err := f.svc.CreatePairing(ctx, f.manager, f.shop.ID, domain.PurposeRegister, " レジ1 ")
	if err != nil || len(code) != 6 || exp.Sub(f.svc.Clock.Now()) != domain.PairingTTL {
		t.Fatalf("コード: %q %v %v", code, exp, err)
	}
	if _, _, err := f.svc.Pair(ctx, "10.0.0.1", "000000x"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("不正なコード: %v", err)
	}
	token, dev, err := f.svc.Pair(ctx, "10.0.0.1", code[:3]+"-"+code[3:])
	if err != nil || dev.Purpose != domain.PurposeRegister || dev.Name != "レジ1" || token == "" {
		t.Fatalf("登録: %+v %v", dev, err)
	}
	if _, _, err := f.svc.Pair(ctx, "10.0.0.1", code); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("コードは1回限り: %v", err)
	}
	ref, err := f.svc.DeviceByToken(ctx, token)
	if err != nil || ref.ShopID != f.shop.ID {
		t.Fatalf("端末: %+v %v", ref, err)
	}
	reg := app.Actor{Device: ref}

	// レジの端末: 注文・品切れはできる。商品・設定・売上・ほかの店舗はできない
	o, _, err := f.svc.CreateOrder(ctx, reg, f.shop.ID, app.NewOrder{ID: newID(), Lines: []app.LineInput{{ProductID: m.yakisoba.ID, Qty: 1}}})
	if err != nil || o.Actor != "device:"+ref.ID.String() {
		t.Fatalf("端末の注文: %+v %v", o, err)
	}
	if _, err := f.svc.SetSoldOut(ctx, reg, f.shop.ID, m.drink.ID, true); err != nil {
		t.Fatalf("端末の品切れ: %v", err)
	}
	if _, err := f.svc.CreateProduct(ctx, reg, f.shop.ID, app.ProductInput{Name: ptr("x"), Price: ptr(1)}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("端末は商品を作れない: %v", err)
	}
	if _, err := f.svc.Sales(ctx, reg, f.shop.ID, time.Time{}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("端末は売上を見られない: %v", err)
	}
	other, _ := f.svc.CreateShop(ctx, f.committee, app.NewShop{Code: "other", Name: "ほか"})
	if _, err := f.svc.GetCatalog(ctx, reg, other.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("ほかの店舗: %v", err)
	}
	// 呼び出し表示
	b, err := f.svc.GetBoard(ctx, reg, f.shop.ID)
	if err != nil || len(b.Preparing) != 1 || b.Preparing[0] != o.Number {
		t.Fatalf("呼び出し表示: %+v %v", b, err)
	}
	disp := app.Actor{Device: &app.DeviceRef{ID: ref.ID, ShopID: f.shop.ID, Purpose: domain.PurposeDisplay}}
	if _, err := f.svc.Advance(ctx, disp, f.shop.ID, o.ID, domain.KitchenCooking); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("表示の端末は操作できない: %v", err)
	}

	// 一覧と取り消し → 使えなくなる
	list, err := f.svc.ListDevices(ctx, f.manager, f.shop.ID)
	if err != nil || len(list) != 1 || list[0].LastSeenAt == nil {
		t.Fatalf("一覧: %+v %v", list, err)
	}
	if err := f.svc.RevokeDevice(ctx, f.manager, f.shop.ID, ref.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.DeviceByToken(ctx, token); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("取り消した端末: %v", err)
	}
	// 期限切れのコード・端末
	code2, _, _ := f.svc.CreatePairing(ctx, f.manager, f.shop.ID, domain.PurposeKitchen, "キッチン")
	f.svc.Clock.(*clock.Fake).Advance(11 * time.Minute)
	if _, _, err := f.svc.Pair(ctx, "10.0.0.2", code2); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("期限切れのコード: %v", err)
	}
	code3, _, _ := f.svc.CreatePairing(ctx, f.manager, f.shop.ID, domain.PurposeKitchen, "キッチン")
	token3, _, err := f.svc.Pair(ctx, "10.0.0.2", code3)
	if err != nil {
		t.Fatal(err)
	}
	f.svc.Clock.(*clock.Fake).Advance(domain.DeviceMaxAge + time.Minute)
	if _, err := f.svc.DeviceByToken(ctx, token3); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("期限切れの端末: %v", err)
	}
	// コードの試行の上限
	for range domain.PairingAttempts {
		_, _, _ = f.svc.Pair(ctx, "10.0.0.3", "999999")
	}
	if _, _, err := f.svc.Pair(ctx, "10.0.0.3", "999999"); !errors.Is(err, domain.ErrRateLimited) {
		t.Fatalf("試行の上限: %v", err)
	}
}
