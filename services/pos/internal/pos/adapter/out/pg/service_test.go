package pg

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	auditpg "github.com/fumikun/hr/libs/go/audit/adapter/out/pg"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/pos/internal/pos/app"
	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

type fixture struct {
	pool      *pgxpool.Pool
	svc       *app.Service
	committee app.Actor
	manager   app.Actor
	staff     app.Actor
	outsider  app.Actor
	shop      *app.Shop
}

func addPerson(t *testing.T, pool *pgxpool.Pool, name string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := pool.Exec(context.Background(), `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, $2, $3, 'student')`,
		id, id.String()+"@example.test", name); err != nil {
		t.Fatal(err)
	}
	return id
}

func setup(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	pool := testdb.New(t, true)
	r := tx.NewRunner(pool)
	c := clock.NewFake(time.Date(2027, 11, 3, 1, 0, 0, 0, time.UTC))
	st := NewStore(r)
	f := &fixture{pool: pool, svc: &app.Service{Store: st, Mobile: st, Runner: r, Clock: c, IDs: idgen.V7{},
		Audit: auditpg.NewRecorder(r, c, idgen.V7{}), Events: &Events{R: r}}}
	f.committee = app.Actor{Person: addPerson(t, pool, "委員"), Committee: true, StepUp: true} // 固定の変更は再認証が要る（21-FR-92）
	f.manager = app.Actor{Person: addPerson(t, pool, "店長")}
	f.staff = app.Actor{Person: addPerson(t, pool, "担当")}
	f.outsider = app.Actor{Person: addPerson(t, pool, "ほか")}
	sh, err := f.svc.CreateShop(ctx, f.committee, app.NewShop{Code: "4S-Yakisoba", Name: "4S 焼きそば"})
	if err != nil {
		t.Fatal(err)
	}
	f.shop = sh
	if err := f.svc.PutMember(ctx, f.committee, sh.ID, f.manager.Person, domain.RoleManager); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.PutMember(ctx, f.manager, sh.ID, f.staff.Person, domain.RoleStaff); err != nil {
		t.Fatal(err)
	}
	return f
}

func ptr[T any](v T) *T { return &v }

func TestShopAccess(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	if f.shop.Code != "4s-yakisoba" || f.shop.Status != domain.ShopPreparing || f.shop.Settings.AutoServeNoKitchen {
		t.Fatalf("作成: %+v", f.shop)
	}
	if _, err := f.svc.CreateShop(ctx, f.manager, app.NewShop{Code: "xx", Name: "x"}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("店長は店舗を作れない: %v", err)
	}
	if _, err := f.svc.CreateShop(ctx, f.committee, app.NewShop{Code: "4s-yakisoba", Name: "x"}); !errors.Is(err, domain.ErrCodeTaken) {
		t.Errorf("コードの重複: %v", err)
	}
	// 一覧: 担当は自分の店舗だけ、委員会は全店舗、ほかの人は空
	other, _ := f.svc.CreateShop(ctx, f.committee, app.NewShop{Code: "band", Name: "軽音"})
	for _, c := range []struct {
		a    app.Actor
		want int
		role domain.Role
	}{{f.staff, 1, domain.RoleStaff}, {f.committee, 2, ""}, {f.outsider, 0, ""}} {
		got, err := f.svc.ListShops(ctx, c.a)
		if err != nil || len(got) != c.want || (c.want == 1 && got[0].MyRole != c.role) {
			t.Errorf("一覧 %v: %+v %v", c.a.Person, got, err)
		}
	}
	if _, err := f.svc.GetShop(ctx, f.outsider, f.shop.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("担当でない人には店舗があることも見せない: %v", err)
	}
	if _, err := f.svc.GetShop(ctx, f.staff, other.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("ほかの店舗: %v", err)
	}
	// 担当は設定を変えられない。店長は変えられる。版が古ければ競合
	if _, err := f.svc.UpdateShop(ctx, f.staff, f.shop.ID, 1, app.ShopPatch{Name: ptr("x")}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("担当の設定変更: %v", err)
	}
	sh, err := f.svc.UpdateShop(ctx, f.manager, f.shop.ID, 1, app.ShopPatch{Status: ptr(domain.ShopOpen), MobileEnabled: ptr(true), MobileQueueLimit: ptr(15)})
	if err != nil || sh.Version != 2 || sh.Status != domain.ShopOpen || !sh.MobileEnabled || *sh.MobileQueueLimit != 15 {
		t.Fatalf("店長の設定変更: %+v %v", sh, err)
	}
	if _, err := f.svc.UpdateShop(ctx, f.manager, f.shop.ID, 1, app.ShopPatch{Name: ptr("x")}); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("古い版: %v", err)
	}
	if _, err := f.svc.UpdateShop(ctx, f.manager, f.shop.ID, 2, app.ShopPatch{Code: ptr("new")}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("コードは委員会だけ: %v", err)
	}
	if _, err := f.svc.UpdateShop(ctx, f.manager, f.shop.ID, 2, app.ShopPatch{Locked: &domain.Locks{domain.LockPrices}}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("固定は委員会だけ: %v", err)
	}
	// 委員会が受付を固定すると、店長は受付を切り替えられない
	if _, err := f.svc.UpdateShop(ctx, f.committee, f.shop.ID, 2, app.ShopPatch{Locked: &domain.Locks{domain.LockMobile, domain.LockMobile}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.UpdateShop(ctx, f.manager, f.shop.ID, 3, app.ShopPatch{MobileEnabled: ptr(false)}); !errors.Is(err, domain.ErrLocked) {
		t.Errorf("固定した受付: %v", err)
	}
	sh, _ = f.svc.GetShop(ctx, f.manager, f.shop.ID)
	if len(sh.Locked) != 1 || sh.MyRole != domain.RoleManager {
		t.Errorf("固定の重複は1つにまとめる: %+v", sh)
	}
	var n int
	_ = f.pool.QueryRow(ctx, `SELECT count(*) FROM audit_event WHERE action = 'pos.shop.lock'`).Scan(&n)
	if n != 1 {
		t.Errorf("固定の操作履歴: %d", n)
	}
}

func TestMembers(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	if err := f.svc.PutMember(ctx, f.staff, f.shop.ID, f.outsider.Person, domain.RoleStaff); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("担当は担当者を足せない: %v", err)
	}
	if err := f.svc.PutMember(ctx, f.manager, f.shop.ID, f.manager.Person, domain.RoleStaff); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("店長は自分を下げられない: %v", err)
	}
	if err := f.svc.DeleteMember(ctx, f.manager, f.shop.ID, f.manager.Person); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("店長は自分を外せない: %v", err)
	}
	if err := f.svc.PutMember(ctx, f.manager, f.shop.ID, uuid.New(), domain.RoleStaff); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("いない人: %v", err)
	}
	ms, err := f.svc.ListMembers(ctx, f.staff, f.shop.ID)
	if err != nil || len(ms) != 2 || ms[0].Role != domain.RoleManager || ms[0].Name != "店長" {
		t.Fatalf("担当者の一覧: %+v %v", ms, err)
	}
	if err := f.svc.DeleteMember(ctx, f.manager, f.shop.ID, f.staff.Person); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.GetShop(ctx, f.staff, f.shop.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("外れた担当: %v", err)
	}
	if err := f.svc.DeleteMember(ctx, f.manager, f.shop.ID, f.staff.Person); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("2回目: %v", err)
	}
}

func TestProductsAndLocks(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	cat, err := f.svc.CreateCategory(ctx, f.manager, f.shop.ID, "フード", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateProduct(ctx, f.staff, f.shop.ID, app.ProductInput{Name: ptr("x"), Price: ptr(1)}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("担当は商品を足せない: %v", err)
	}
	if _, err := f.svc.CreateProduct(ctx, f.manager, f.shop.ID, app.ProductInput{Name: ptr("x"), Price: ptr(-1)}); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("負の価格: %v", err)
	}
	if _, err := f.svc.CreateProduct(ctx, f.manager, f.shop.ID, app.ProductInput{Name: ptr("x"), Price: ptr(1), CategoryID: ptr(uuid.New())}); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("ないカテゴリ: %v", err)
	}
	p, err := f.svc.CreateProduct(ctx, f.manager, f.shop.ID, app.ProductInput{Name: ptr("焼きそば"), Price: ptr(300), CategoryID: &cat.ID, Stock: ptr(50)})
	if err != nil || *p.Stock != 50 || p.SoldOut || !p.NeedsKitchen {
		t.Fatalf("商品の作成: %+v %v", p, err)
	}
	drink, _ := f.svc.CreateProduct(ctx, f.manager, f.shop.ID, app.ProductInput{Name: ptr("お茶"), Price: ptr(100), NeedsKitchen: ptr(false), Sort: ptr(2)})
	c, err := f.svc.GetCatalog(ctx, f.staff, f.shop.ID)
	if err != nil || len(c.Categories) != 1 || len(c.Products) != 2 || c.Products[1].ID != drink.ID {
		t.Fatalf("カタログ: %+v %v", c, err)
	}

	// 委員会が価格と商品を固定する
	if _, err := f.svc.UpdateShop(ctx, f.committee, f.shop.ID, 1, app.ShopPatch{Locked: &domain.Locks{domain.LockPrices, domain.LockProducts}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.UpdateProduct(ctx, f.manager, f.shop.ID, p.ID, 1, app.ProductInput{Price: ptr(350)}); !errors.Is(err, domain.ErrLocked) {
		t.Errorf("固定した価格: %v", err)
	}
	if _, err := f.svc.CreateProduct(ctx, f.manager, f.shop.ID, app.ProductInput{Name: ptr("x"), Price: ptr(1)}); !errors.Is(err, domain.ErrLocked) {
		t.Errorf("固定した商品の追加: %v", err)
	}
	if err := f.svc.DeleteProduct(ctx, f.manager, f.shop.ID, drink.ID); !errors.Is(err, domain.ErrLocked) {
		t.Errorf("固定した商品の削除: %v", err)
	}
	// 名前・表示は固定されていない
	p, err = f.svc.UpdateProduct(ctx, f.manager, f.shop.ID, p.ID, 1, app.ProductInput{Name: ptr("ソース焼きそば"), Price: ptr(300), ClearCategory: true})
	if err != nil || p.Name != "ソース焼きそば" || p.CategoryID != nil || p.Version != 2 {
		t.Fatalf("名前の変更（同じ価格は固定に触れない）: %+v %v", p, err)
	}
	// 委員会は固定を越えて価格を変えられ、操作履歴に残る
	p, err = f.svc.UpdateProduct(ctx, f.committee, f.shop.ID, p.ID, 2, app.ProductInput{Price: ptr(350)})
	if err != nil || p.Price != 350 {
		t.Fatalf("委員会の価格の変更: %+v %v", p, err)
	}
	var remote bool
	if err := f.pool.QueryRow(ctx, `SELECT (changes->>'remote')::boolean FROM audit_event WHERE action = 'pos.product.price'`).Scan(&remote); err != nil || !remote {
		t.Errorf("価格の変更の操作履歴（遠隔の印）: %v %v", remote, err)
	}
	if _, err := f.svc.UpdateProduct(ctx, f.manager, f.shop.ID, p.ID, 2, app.ProductInput{Name: ptr("y")}); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("古い版: %v", err)
	}
}

// TestAllergensAndSort はアレルゲン（未登録と該当なしの区別。21-FR-10）と並び順（21-FR-15）を確かめる。
func TestAllergensAndSort(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	mk := func(name string, al *[]string) *app.Product {
		t.Helper()
		p, err := f.svc.CreateProduct(ctx, f.manager, f.shop.ID, app.ProductInput{Name: ptr(name), Price: ptr(100), Allergens: al})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	names := func() (out []string) {
		t.Helper()
		c, err := f.svc.GetCatalog(ctx, f.staff, f.shop.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range c.Products {
			out = append(out, p.Name)
		}
		return out
	}
	unset, none, set := mk("う", nil), mk("い", &[]string{}), mk("あ", &[]string{"egg", "wheat", "egg"})
	c, err := f.svc.GetCatalog(ctx, f.staff, f.shop.ID)
	if err != nil {
		t.Fatal(err)
	}
	// 足した順に並び、未登録（nil）と該当なし（空）は読み直しても区別できる
	if c.Products[0].Allergens != nil || c.Products[1].Allergens == nil || len(c.Products[1].Allergens) != 0 ||
		!slices.Equal(c.Products[2].Allergens, []string{"wheat", "egg"}) {
		t.Fatalf("アレルゲン: %+v", c.Products)
	}
	if _, err := f.svc.UpdateProduct(ctx, f.manager, f.shop.ID, set.ID, 1, app.ProductInput{Allergens: &[]string{"unknown"}}); !errors.Is(err, domain.ErrInvalid) {
		t.Errorf("知らない品目: %v", err)
	}
	if p, err := f.svc.UpdateProduct(ctx, f.manager, f.shop.ID, set.ID, 1, app.ProductInput{Name: ptr("あ2")}); err != nil || len(p.Allergens) != 2 {
		t.Errorf("ほかの項目の変更で消えない: %+v %v", p, err)
	}
	if p, err := f.svc.UpdateProduct(ctx, f.manager, f.shop.ID, set.ID, 2, app.ProductInput{ClearAllergens: true}); err != nil || p.Allergens != nil {
		t.Errorf("未登録に戻す: %+v %v", p, err)
	}

	order := []uuid.UUID{set.ID, unset.ID, none.ID}
	if err := f.svc.SortProducts(ctx, f.staff, f.shop.ID, order); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("担当の並び替え: %v", err)
	}
	for _, bad := range [][]uuid.UUID{order[:2], {set.ID, set.ID, none.ID}, {set.ID, unset.ID, uuid.New()}, nil} {
		if err := f.svc.SortProducts(ctx, f.manager, f.shop.ID, bad); !errors.Is(err, domain.ErrConflict) {
			t.Errorf("足りない・重複・ほかの商品の並び: %v", err)
		}
	}
	if err := f.svc.SortProducts(ctx, f.manager, f.shop.ID, order); err != nil {
		t.Fatal(err)
	}
	mk("新", nil)
	if got := names(); !slices.Equal(got, []string{"あ2", "う", "い", "新"}) {
		t.Errorf("並び（新しい商品は後ろ）: %v", got)
	}
}

func TestSoldOutAndStock(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	p, _ := f.svc.CreateProduct(ctx, f.manager, f.shop.ID, app.ProductInput{Name: ptr("フランクフルト"), Price: ptr(200), Stock: ptr(2)})
	free, _ := f.svc.CreateProduct(ctx, f.manager, f.shop.ID, app.ProductInput{Name: ptr("水"), Price: ptr(100)})

	// 担当は品切れを切り替えられる。ほかの人はできない
	if _, err := f.svc.SetSoldOut(ctx, f.outsider, f.shop.ID, free.ID, true); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("担当でない人: %v", err)
	}
	got, err := f.svc.SetSoldOut(ctx, f.staff, f.shop.ID, free.ID, true)
	if err != nil || !got.SoldOut {
		t.Fatalf("品切れ: %+v %v", got, err)
	}
	got, _ = f.svc.SetSoldOut(ctx, f.staff, f.shop.ID, free.ID, false)
	if got.SoldOut || got.Version != 3 {
		t.Errorf("販売中に戻す: %+v", got)
	}
	if _, err := f.svc.AdjustStock(ctx, f.staff, f.shop.ID, free.ID, 5, domain.StockRestock); !errors.Is(err, domain.ErrNotCounting) {
		t.Errorf("数えない商品の増減: %v", err)
	}

	// 廃棄で0 → 自動で品切れ。0 のままでは販売中に戻せない。仕込みの追加で販売中に戻る
	if _, err := f.svc.AdjustStock(ctx, f.staff, f.shop.ID, p.ID, -3, domain.StockWaste); !errors.Is(err, domain.ErrStockShort) {
		t.Errorf("残数より多い廃棄: %v", err)
	}
	got, err = f.svc.AdjustStock(ctx, f.staff, f.shop.ID, p.ID, -2, domain.StockWaste)
	if err != nil || *got.Stock != 0 || !got.SoldOut {
		t.Fatalf("0 で品切れ: %+v %v", got, err)
	}
	if _, err := f.svc.SetSoldOut(ctx, f.staff, f.shop.ID, p.ID, false); !errors.Is(err, domain.ErrStockShort) {
		t.Errorf("残数0で販売中: %v", err)
	}
	got, err = f.svc.AdjustStock(ctx, f.staff, f.shop.ID, p.ID, 10, domain.StockRestock)
	if err != nil || *got.Stock != 10 || got.SoldOut {
		t.Fatalf("仕込みの追加で販売中: %+v %v", got, err)
	}
	logs, err := f.svc.ListStockLogs(ctx, f.manager, f.shop.ID, p.ID)
	if err != nil || len(logs) != 2 || logs[0].Delta != 10 || logs[0].Stock != 10 || logs[0].Actor != "person:"+f.staff.Person.String() {
		t.Fatalf("増減の記録: %+v %v", logs, err)
	}
	// 在庫を数えるのをやめる・始める
	got, _ = f.svc.UpdateProduct(ctx, f.manager, f.shop.ID, p.ID, got.Version, app.ProductInput{Counting: ptr(false)})
	if got.Stock != nil {
		t.Errorf("数えない: %+v", got)
	}
	got, _ = f.svc.UpdateProduct(ctx, f.manager, f.shop.ID, p.ID, got.Version, app.ProductInput{Counting: ptr(true)})
	if got.Stock == nil || *got.Stock != 0 || !got.SoldOut {
		t.Errorf("0 から数える: %+v", got)
	}
}

// 同時に在庫を減らしても、残数が負にならず、記録の和と残数が合う（21-NFR-03）。
func TestConcurrentStock(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	p, _ := f.svc.CreateProduct(ctx, f.manager, f.shop.ID, app.ProductInput{Name: ptr("唐揚げ"), Price: ptr(300), Stock: ptr(5)})
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, short := 0, 0
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.svc.AdjustStock(ctx, f.staff, f.shop.ID, p.ID, -1, domain.StockWaste)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, domain.ErrStockShort):
				short++
			default:
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if ok != 5 || short != 5 {
		t.Errorf("成功 %d・不足 %d", ok, short)
	}
	var stock int
	var soldOut bool
	_ = f.pool.QueryRow(ctx, `SELECT stock, sold_out FROM pos_product WHERE id = $1`, p.ID).Scan(&stock, &soldOut)
	if stock != 0 || !soldOut {
		t.Errorf("残数 %d 品切れ %v", stock, soldOut)
	}
}

func fakeAt(t time.Time) *clock.Fake { return clock.NewFake(t) }
