package pg

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/pos/internal/pos/app"
	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// fakeNotice は販売届の承認済みの本文を返す（実物は提出の保存先）。
type fakeNotice struct {
	data  json.RawMessage
	err   error
	forms []app.NoticeForm
}

func (n fakeNotice) ApprovedForms(context.Context, uuid.UUID) ([]app.NoticeForm, error) {
	return n.forms, nil
}

func (n fakeNotice) ApprovedData(context.Context, uuid.UUID, uuid.UUID) (json.RawMessage, error) {
	return n.data, n.err
}

// 営業日（2027-11-03 と 11-04）の注文。1日目: 焼きそば2・お茶1（700）と焼きそば1（300）、取り消し1件。2日目: 焼きそば1（300）。
func salesFixture(t *testing.T, f *fixture) menu {
	t.Helper()
	ctx := context.Background()
	m := openShop(t, f)
	order := func(lines ...app.LineInput) *app.Order {
		o, _, err := f.svc.CreateOrder(ctx, f.staff, f.shop.ID, app.NewOrder{ID: newID(), Lines: lines})
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	order(app.LineInput{ProductID: m.yakisoba.ID, Qty: 2}, app.LineInput{ProductID: m.drink.ID, Qty: 1})
	order(app.LineInput{ProductID: m.yakisoba.ID, Qty: 1})
	c := order(app.LineInput{ProductID: m.frank.ID, Qty: 1})
	if _, err := f.svc.CancelOrder(ctx, f.staff, f.shop.ID, c.ID, ""); err != nil {
		t.Fatal(err)
	}
	f.svc.Clock.(*clock.Fake).Advance(24 * time.Hour)
	order(app.LineInput{ProductID: m.yakisoba.ID, Qty: 1})
	return m
}

func TestShopSalesReportRange(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	salesFixture(t, f)
	if _, err := f.svc.SalesReport(ctx, f.staff, f.shop.ID, app.DayRange{}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("担当は CSV の材料を見られない: %v", err)
	}
	if _, err := f.svc.SalesReport(ctx, f.manager, f.shop.ID, app.DayRange{From: f.svc.Clock.Now().AddDate(0, 0, 3), To: f.svc.Clock.Now()}); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("逆の範囲: %v", err)
	}
	rep, err := f.svc.SalesReport(ctx, f.manager, f.shop.ID, app.DayRange{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Totals) != 2 || rep.Totals[0].Orders != 2 || rep.Totals[0].Total != 1000 || rep.Totals[1].Total != 300 {
		t.Fatalf("営業日の合計: %+v", rep.Totals)
	}
	// 1日目の商品: 焼きそば（3個・900円）が先、お茶（1個・100円）。取り消した注文は入らない
	if len(rep.Products) != 3 || rep.Products[0].Name != "焼きそば" || rep.Products[0].Qty != 3 || rep.Products[0].Sales != 900 ||
		rep.Products[1].Name != "お茶" || rep.Products[2].Name != "焼きそば" || rep.Products[2].Day.Equal(rep.Products[0].Day) {
		t.Fatalf("営業日・商品ごと: %+v", rep.Products)
	}
	// 範囲を一日に絞る
	one, err := f.svc.SalesReport(ctx, f.manager, f.shop.ID, app.DayRange{To: rep.Totals[0].Day})
	if err != nil || len(one.Totals) != 1 || len(one.Products) != 2 {
		t.Fatalf("範囲: %+v %v", one, err)
	}
}

func TestAllSalesAndCommitteeOnly(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	salesFixture(t, f) // 1日目 4S 焼きそば 1000円・2件。2日目 300円・1件（この時点の日付）
	// 2店舗目は2日目（いまの営業日）に1件（500円）
	other, err := f.svc.CreateShop(ctx, f.committee, app.NewShop{Code: "other", Name: "ほか"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.UpdateShop(ctx, f.committee, other.ID, 1, app.ShopPatch{Status: ptr(domain.ShopOpen)}); err != nil {
		t.Fatal(err)
	}
	p, err := f.svc.CreateProduct(ctx, f.committee, other.ID, app.ProductInput{Name: ptr("綿あめ"), Price: ptr(250)})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.CreateOrder(ctx, f.committee, other.ID, app.NewOrder{ID: newID(), Lines: []app.LineInput{{ProductID: p.ID, Qty: 2}}}); err != nil {
		t.Fatal(err)
	}

	if _, err := f.svc.AllSales(ctx, f.manager, app.DayRange{}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("店長は全店舗の集計を見られない: %v", err)
	}
	days, err := f.svc.AllSales(ctx, f.committee, app.DayRange{})
	if err != nil {
		t.Fatal(err)
	}
	if len(days) != 2 || len(days[0].Shops) != 1 || days[0].TotalOrders != 2 || days[0].TotalSales != 1000 {
		t.Fatalf("1日目: %+v", days)
	}
	// 2日目は店舗の名前の順（4S 焼きそば・ほか）に並ぶ
	d2 := days[1]
	if len(d2.Shops) != 2 || d2.Shops[0].Name != "4S 焼きそば" || d2.Shops[0].Sales != 300 || d2.Shops[1].Name != "ほか" || d2.Shops[1].Sales != 500 ||
		d2.TotalOrders != 2 || d2.TotalSales != 800 {
		t.Fatalf("2日目: %+v", d2)
	}
}

func TestPauseForParticipation(t *testing.T) {
	ctx := tx.WithSystem(context.Background())
	f := setup(t)
	pid := uuid.New()
	sh, err := f.svc.CreateShop(ctx, f.committee, app.NewShop{Code: "shop-p", Name: "参加の店", ParticipationID: &pid})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.UpdateShop(ctx, f.committee, sh.ID, 1, app.ShopPatch{Status: ptr(domain.ShopOpen), MobileEnabled: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	// 参加に店舗がなければ何もしない
	if err := f.svc.PauseForParticipation(ctx, uuid.New()); err != nil {
		t.Fatalf("店舗のない参加: %v", err)
	}
	if err := f.svc.PauseForParticipation(ctx, pid); err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.GetShop(ctx, f.committee, sh.ID)
	if err != nil || got.Status != domain.ShopPaused || got.Version != 3 {
		t.Fatalf("休止になる: %+v %v", got, err)
	}
	// 同じお知らせが二度届いても、版は変わらない
	if err := f.svc.PauseForParticipation(ctx, pid); err != nil {
		t.Fatal(err)
	}
	again, _ := f.svc.GetShop(ctx, f.committee, sh.ID)
	if again.Version != got.Version {
		t.Fatalf("二度目で変わった: 版 %d → %d", got.Version, again.Version)
	}
	// 休止の店舗では注文を受けない
	p, err := f.svc.CreateProduct(ctx, f.committee, sh.ID, app.ProductInput{Name: ptr("お茶"), Price: ptr(100)})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.CreateOrder(ctx, f.committee, sh.ID, app.NewOrder{ID: newID(), Lines: []app.LineInput{{ProductID: p.ID, Qty: 1}}}); !errors.Is(err, domain.ErrShopClosed) {
		t.Fatalf("休止の店舗で注文できた: %v", err)
	}
}

func TestImportSalesNotice(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	req := uuid.New()
	items := `{"form":{"items":[
		{"name":"焼きそば","price":300},
		{"name":"たこ焼き","price":"400"},
		{"name":"  ","price":200},
		{"name":"フランク","price":"abc"},
		{"name":"焼きそば","price":350},
		{"name":"たこ焼き","price":400},
		{"price":100},
		{"name":"高すぎ","price":999999}
	]}}`
	in := app.NoticeImport{RequirementID: req, Field: "form.items", NameKey: "name", PriceKey: "price"}
	f.svc.Notice = fakeNotice{data: json.RawMessage(items)}

	// 販売届は店舗の参加のもの。参加がなければ取り込めない
	if _, err := f.svc.ImportSalesNotice(ctx, f.manager, f.shop.ID, in); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("参加がない店舗: %v", err)
	}
	pid := uuid.New()
	sh, err := f.svc.CreateShop(ctx, f.committee, app.NewShop{Code: "with-pid", Name: "販売届の店", ParticipationID: &pid})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.PutMember(ctx, f.committee, sh.ID, f.manager.Person, domain.RoleManager); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.PutMember(ctx, f.manager, sh.ID, f.staff.Person, domain.RoleStaff); err != nil {
		t.Fatal(err)
	}

	if _, err := f.svc.ImportSalesNotice(ctx, f.staff, sh.ID, in); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("担当は取り込めない: %v", err)
	}
	if _, err := f.svc.ImportSalesNotice(ctx, f.outsider, sh.ID, in); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("ほかの人には店舗が見えない: %v", err)
	}
	if _, err := f.svc.ImportSalesNotice(ctx, f.manager, sh.ID, app.NoticeImport{RequirementID: req, Field: "x"}); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("項目の不足: %v", err)
	}
	f.svc.Notice = fakeNotice{err: domain.ErrNotFound}
	if _, err := f.svc.ImportSalesNotice(ctx, f.manager, sh.ID, in); !errors.Is(err, domain.ErrNoNotice) {
		t.Errorf("承認済みの販売届がない: %v", err)
	}
	f.svc.Notice = fakeNotice{data: json.RawMessage(items)}

	// 価格が固定されていても、届けの価格で新しい商品は取り込める
	if _, err := f.svc.UpdateShop(ctx, f.committee, sh.ID, 1, app.ShopPatch{Locked: &domain.Locks{domain.LockPrices}}); err != nil {
		t.Fatal(err)
	}
	res, err := f.svc.ImportSalesNotice(ctx, f.manager, sh.ID, in)
	if err != nil {
		t.Fatalf("取り込み: %v", err)
	}
	if len(res.Created) != 2 || res.Created[0].Name != "焼きそば" || res.Created[0].Price != 300 ||
		res.Created[1].Name != "たこ焼き" || res.Created[1].Price != 400 {
		t.Fatalf("作った商品: %+v", res.Created)
	}
	// 飛ばした件: 名前が空・価格が数でない・同じ名前（既にある・届けの中の二度目）・名前がない・価格が範囲外
	want := []string{"name is empty", "price is not a whole number", "already exists", "already exists", "name is missing", "price is out of range"}
	if len(res.Skipped) != len(want) {
		t.Fatalf("飛ばした件: %+v", res.Skipped)
	}
	for i, w := range want {
		if !strings.Contains(res.Skipped[i].Reason, w) {
			t.Errorf("飛ばした理由 %d: %+v（%s を含むはず）", i, res.Skipped[i], w)
		}
	}
	// 同じ届けをもう一度取り込んでも、増えない
	again, err := f.svc.ImportSalesNotice(ctx, f.manager, sh.ID, in)
	// 作った二つは、今度は既にあるものとして飛ばす（合わせて8件）
	if err != nil || len(again.Created) != 0 || len(again.Skipped) != 8 {
		t.Fatalf("再取り込み: %+v %v", again, err)
	}
	// 商品の追加が固定されているとき、店長は取り込めない（委員会は固定を越えられる）
	if _, err := f.svc.UpdateShop(ctx, f.committee, sh.ID, 2, app.ShopPatch{Locked: &domain.Locks{domain.LockProducts}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ImportSalesNotice(ctx, f.manager, sh.ID, in); !errors.Is(err, domain.ErrLocked) {
		t.Errorf("商品の固定: %v", err)
	}
}

func TestSignageQuantitiesOnly(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	m := salesFixture(t, f)
	if _, err := f.svc.Signage(ctx, &app.DeviceRef{ID: uuid.New(), ShopID: f.shop.ID, Purpose: domain.PurposeRegister}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("レジの端末では使えない: %v", err)
	}
	if _, err := f.svc.Signage(ctx, nil); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("端末でない: %v", err)
	}
	// 今日（2日目）の売れた数: 焼きそば1。1日目の数は入らない
	sg, err := f.svc.Signage(ctx, &app.DeviceRef{ID: uuid.New(), ShopID: f.shop.ID, Purpose: domain.PurposeSignage})
	if err != nil {
		t.Fatal(err)
	}
	if len(sg.Items) != 1 || sg.Items[0].ProductID != m.yakisoba.ID || sg.Items[0].Qty != 1 || sg.Items[0].Name != "焼きそば" {
		t.Fatalf("今日の売れた数: %+v", sg)
	}
	if _, err := f.svc.Signage(ctx, &app.DeviceRef{ID: uuid.New(), ShopID: uuid.New(), Purpose: domain.PurposeSignage}); err != nil {
		t.Fatalf("店舗の無い端末: %v", err)
	}
}
