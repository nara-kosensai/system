package pg

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/outbox"
	"github.com/fumikun/hr/services/pos/internal/pos/app"
	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

type sent struct {
	endpoint string
	body     map[string]string
}

type fakePush struct {
	mu   sync.Mutex
	sent []sent
	gone map[string]bool
}

func (p *fakePush) PublicKey() string { return "BPUB" }
func (p *fakePush) Validate(s app.PushSub) error {
	if s.Endpoint == "" {
		return errors.New("bad")
	}
	return nil
}
func (p *fakePush) Send(_ context.Context, s app.PushSub, payload []byte, _ string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.gone[s.Endpoint] {
		return app.ErrPushGone
	}
	var b map[string]string
	_ = json.Unmarshal(payload, &b)
	p.sent = append(p.sent, sent{s.Endpoint, b})
	return nil
}

func token(i int) string {
	return base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("secret-token-%04d", i)))
}

func mobileIn(i int, lines ...app.LineInput) app.MobileOrderInput {
	return app.MobileOrderInput{ID: newID(), Token: token(i), DeviceID: "device-0123456789", Lines: lines}
}

func TestMobileOrderFlow(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	m := openShop(t, f)
	push := &fakePush{gone: map[string]bool{}}
	f.svc.Push = push
	f.svc.Outbox = outbox.NewStore(idgen.V7{}, f.svc.Clock)

	// 受付を止めている（既定）→ メニューは見えるが注文できない
	menu, err := f.svc.Menu(ctx, "4S-YAKISOBA")
	if err != nil || menu.State != domain.MobilePaused || menu.PushKey != "BPUB" || len(menu.Products) != 3 || menu.Products[0].Price == 0 {
		t.Fatalf("メニュー: %+v %v", menu, err)
	}
	if _, _, err := f.svc.CreateMobileOrder(ctx, "10.0.0.1", "4s-yakisoba", mobileIn(1, app.LineInput{ProductID: m.yakisoba.ID, Qty: 1})); !errors.Is(err, domain.ErrMobileClosed) {
		t.Fatalf("停止中: %v", err)
	}
	if _, err := f.svc.UpdateShop(ctx, f.manager, f.shop.ID, 2, app.ShopPatch{MobileEnabled: ptr(true), MobileQueueLimit: ptr(2)}); err != nil {
		t.Fatal(err)
	}
	// 品数の上限（21-FR-56）
	if _, _, err := f.svc.CreateMobileOrder(ctx, "10.0.0.1", "4s-yakisoba", mobileIn(1, app.LineInput{ProductID: m.yakisoba.ID, Qty: 11})); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("品数: %v", err)
	}
	// 注文 → 番号、前に0組。同じ ID の再送は同じ注文
	in := mobileIn(1, app.LineInput{ProductID: m.yakisoba.ID, Qty: 2})
	o1, created, err := f.svc.CreateMobileOrder(ctx, "10.0.0.1", "4s-yakisoba", in)
	if err != nil || !created || o1.Number != 1 || o1.Total != 600 || o1.Ahead != 0 || !o1.Cancellable || o1.ShopName != "4S 焼きそば" {
		t.Fatalf("注文: %+v %v", o1, err)
	}
	again, created, err := f.svc.CreateMobileOrder(ctx, "10.0.0.1", "4s-yakisoba", in)
	if err != nil || created || again.Number != 1 {
		t.Fatalf("再送: %+v %v", again, err)
	}
	bad := in
	bad.Token = token(99)
	if _, _, err := f.svc.CreateMobileOrder(ctx, "10.0.0.1", "4s-yakisoba", bad); !errors.Is(err, domain.ErrIDReused) {
		t.Fatalf("ほかのトークンの再送: %v", err)
	}
	// 2件目 → 前に1組。上限2で自動停止
	o2, _, err := f.svc.CreateMobileOrder(ctx, "10.0.0.2", "4s-yakisoba", mobileIn(2, app.LineInput{ProductID: m.yakisoba.ID, Qty: 1}))
	if err != nil || o2.Ahead != 1 {
		t.Fatalf("2件目: %+v %v", o2, err)
	}
	var mc domain.MobileClosedError
	if _, _, err := f.svc.CreateMobileOrder(ctx, "10.0.0.3", "4s-yakisoba", mobileIn(3, app.LineInput{ProductID: m.drink.ID, Qty: 1})); !errors.As(err, &mc) || mc.State != domain.MobileQueueFull {
		t.Fatalf("待ちの上限: %v", err)
	}
	// 来場者の取り消し（調理の前だけ）→ 待ちが減って再開
	c, err := f.svc.CancelMobileOrder(ctx, token(2))
	if err != nil || c.Kitchen != domain.KitchenCancelled || c.Cancellable {
		t.Fatalf("取り消し: %+v %v", c, err)
	}
	if menu, _ := f.svc.Menu(ctx, "4s-yakisoba"); menu.State != domain.MobileAccepting || menu.Waiting != 1 {
		t.Fatalf("再開: %+v", menu)
	}

	// Push を購読 → 調理中 → できあがりでアウトボックスに予約され、送ると店名と番号が届く
	if err := f.svc.SubscribePush(ctx, token(1), app.PushSub{Endpoint: "https://push.example/a", P256dh: "k", Auth: "a"}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SubscribePush(ctx, token(1), app.PushSub{Endpoint: "https://push.example/gone", P256dh: "k", Auth: "a"}); err != nil {
		t.Fatal(err)
	}
	push.gone["https://push.example/gone"] = true
	full, _ := f.svc.MobileOrder(ctx, token(1))
	if full.Kitchen != domain.KitchenReceived {
		t.Fatalf("%+v", full)
	}
	var ord uuid.UUID
	if err := f.pool.QueryRow(ctx, `SELECT id FROM pos_order WHERE public_token_hash = $1`, app.HashSecret(token(1))).Scan(&ord); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Advance(ctx, f.staff, f.shop.ID, ord, domain.KitchenCooking); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CancelMobileOrder(ctx, token(1)); !errors.Is(err, domain.ErrTransition) {
		t.Fatalf("調理中は取り消せない: %v", err)
	}
	if _, err := f.svc.Advance(ctx, f.staff, f.shop.ID, ord, domain.KitchenReady); err != nil {
		t.Fatal(err)
	}
	var topic string
	_ = f.pool.QueryRow(ctx, `SELECT topic FROM outbox_events WHERE aggregate_id = $1`, ord).Scan(&topic)
	if topic != app.TopicOrderReady {
		t.Fatalf("アウトボックス: %q", topic)
	}
	if err := f.svc.SendReady(ctx, ord); err != nil {
		t.Fatal(err)
	}
	if len(push.sent) != 1 || push.sent[0].body["title"] != "4S 焼きそば" || push.sent[0].body["url"] != "/m/4s-yakisoba" {
		t.Fatalf("送った: %+v", push.sent)
	}
	var subs int
	_ = f.pool.QueryRow(ctx, `SELECT count(*) FROM pos_push_subscription`).Scan(&subs)
	if subs != 1 {
		t.Fatalf("410 の購読は消す: %d", subs)
	}
	// 2回目の配信（少なくとも1回）でも重ねて送らない
	_ = f.svc.SendReady(ctx, ord)
	if len(push.sent) != 1 {
		t.Fatalf("重ねて送った: %d", len(push.sent))
	}
	// 3分たっても受け取られない → もう一度だけ
	f.svc.Clock.(*clock.Fake).Advance(4 * time.Minute)
	if n, err := f.svc.SendReminders(ctx); err != nil || n != 1 || len(push.sent) != 2 {
		t.Fatalf("もう一度: %d %v %d", n, err, len(push.sent))
	}
	if n, _ := f.svc.SendReminders(ctx); n != 0 {
		t.Fatal("2回目は送らない")
	}
	// 受け渡しから1日で購読を消す
	if _, err := f.svc.Advance(ctx, f.staff, f.shop.ID, ord, domain.KitchenServed); err != nil {
		t.Fatal(err)
	}
	f.svc.Clock.(*clock.Fake).Advance(25 * time.Hour)
	if err := f.svc.CleanupEvents(ctx); err != nil {
		t.Fatal(err)
	}
	_ = f.pool.QueryRow(ctx, `SELECT count(*) FROM pos_push_subscription`).Scan(&subs)
	if subs != 0 {
		t.Fatalf("購読が残っている: %d", subs)
	}
	// 知らないトークン
	if _, err := f.svc.MobileOrder(ctx, token(77)); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("知らないトークン: %v", err)
	}
}

func TestMobileLimits(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	m := openShop(t, f)
	if _, err := f.svc.UpdateShop(ctx, f.manager, f.shop.ID, 2, app.ShopPatch{MobileEnabled: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	line := app.LineInput{ProductID: m.drink.ID, Qty: 1}
	// 同じ端末の未受け取りは3件まで
	for i := range 3 {
		if _, _, err := f.svc.CreateMobileOrder(ctx, "10.0.0.1", "4s-yakisoba", mobileIn(i, line)); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := f.svc.CreateMobileOrder(ctx, "10.0.0.1", "4s-yakisoba", mobileIn(3, line)); !errors.Is(err, domain.ErrTooManyOpen) {
		t.Fatalf("未受け取りの上限: %v", err)
	}
	// 端末の頻度の上限（10分で6回）
	for i := 4; i < 6; i++ {
		_, _, _ = f.svc.CreateMobileOrder(ctx, "10.0.0.1", "4s-yakisoba", mobileIn(i, line))
	}
	if _, _, err := f.svc.CreateMobileOrder(ctx, "10.0.0.1", "4s-yakisoba", mobileIn(6, line)); !errors.Is(err, domain.ErrRateLimited) {
		t.Fatalf("頻度: %v", err)
	}
	// 委員会の全店舗の停止
	if err := f.svc.SetMobilePaused(ctx, f.manager, true); !errors.Is(err, domain.ErrForbidden) {
		t.Fatal(err)
	}
	if err := f.svc.SetMobilePaused(ctx, f.committee, true); err != nil {
		t.Fatal(err)
	}
	if menu, _ := f.svc.Menu(ctx, "4s-yakisoba"); menu.State != domain.MobileGlobalPause {
		t.Fatalf("全店舗の停止: %+v", menu.State)
	}
	_ = f.svc.SetMobilePaused(ctx, f.committee, false)
	// 30分たった未受け取りの注文を一括で取り消す（在庫を戻す）
	f.svc.Clock.(*clock.Fake).Advance(31 * time.Minute)
	if _, err := f.svc.CancelStaleMobile(ctx, f.outsider, f.shop.ID, 0); !errors.Is(err, domain.ErrForbidden) {
		t.Fatal(err)
	}
	n, err := f.svc.CancelStaleMobile(ctx, f.staff, f.shop.ID, 0)
	if err != nil || n != 3 {
		t.Fatalf("一括取り消し: %d %v", n, err)
	}
	// 取り消したので、同じ端末でまた注文できる
	if _, _, err := f.svc.CreateMobileOrder(ctx, "10.0.0.9", "4s-yakisoba", app.MobileOrderInput{ID: newID(), Token: token(50),
		DeviceID: "device-0123456789", Lines: []app.LineInput{line}}); err != nil {
		t.Fatalf("取り消しのあと: %v", err)
	}
	// 準備中の店舗のメニューは見せない
	other, _ := f.svc.CreateShop(ctx, f.committee, app.NewShop{Code: "other", Name: "ほか"})
	if _, err := f.svc.Menu(ctx, other.Code); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("準備中: %v", err)
	}
}
