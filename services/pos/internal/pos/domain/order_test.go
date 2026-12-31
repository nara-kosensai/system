package domain

import (
	"errors"
	"testing"
	"time"
)

func lines(kitchen ...bool) []Line {
	out := []Line{}
	for _, k := range kitchen {
		out = append(out, Line{UnitPrice: 100, Qty: 2, NeedsKitchen: k})
	}
	return out
}

func TestInitialKitchen(t *testing.T) {
	if InitialKitchen(lines(true, false), true) != KitchenReceived {
		t.Error("調理の要る明細があれば受付")
	}
	if InitialKitchen(lines(false), true) != KitchenServed {
		t.Error("調理なし・即時の完了")
	}
	if InitialKitchen(lines(false), false) != KitchenReady {
		t.Error("即時の完了をしない店")
	}
	if Total(lines(true, false)) != 400 {
		t.Error("合計")
	}
}

func TestAdvance(t *testing.T) {
	o := Order{Kitchen: KitchenReceived, Lines: lines(true)}
	if err := o.Advance(KitchenCooking); err != nil {
		t.Fatal(err)
	}
	if err := o.Advance(KitchenReceived); !errors.Is(err, ErrTransition) {
		t.Errorf("進めるで戻せない: %v", err)
	}
	if err := o.Advance(KitchenServed); err != nil {
		t.Fatal(err)
	}
	if err := o.Advance(KitchenServed); !errors.Is(err, ErrTransition) {
		t.Errorf("受け渡し済みから: %v", err)
	}
	c := Order{Kitchen: KitchenCancelled}
	if err := c.Advance(KitchenCooking); !errors.Is(err, ErrTransition) {
		t.Errorf("取り消した注文: %v", err)
	}
}

func TestRevert(t *testing.T) {
	o := Order{Kitchen: KitchenServed, Lines: lines(true)}
	for _, want := range []KitchenStatus{KitchenReady, KitchenCooking, KitchenReceived} {
		if got, err := o.Revert(); err != nil || got != want {
			t.Fatalf("%s: %s %v", want, got, err)
		}
	}
	if _, err := o.Revert(); !errors.Is(err, ErrTransition) {
		t.Errorf("受付より前はない: %v", err)
	}
	n := Order{Kitchen: KitchenReady, Lines: lines(false)}
	if _, err := n.Revert(); !errors.Is(err, ErrTransition) {
		t.Errorf("調理なしのできあがりは戻せない: %v", err)
	}
}

func TestMarkLine(t *testing.T) {
	o := Order{Kitchen: KitchenReceived, Lines: lines(true, false, true)}
	if _, err := o.MarkLine(1, true); !errors.Is(err, ErrInvalid) {
		t.Errorf("調理なしの明細: %v", err)
	}
	if ready, err := o.MarkLine(0, true); err != nil || ready || o.Kitchen != KitchenCooking {
		t.Fatalf("1つ目: %v %v %s", ready, err, o.Kitchen)
	}
	if ready, err := o.MarkLine(2, true); err != nil || !ready || o.Kitchen != KitchenReady {
		t.Fatalf("全部で、できあがり: %v %v %s", ready, err, o.Kitchen)
	}
	if _, err := o.MarkLine(0, false); !errors.Is(err, ErrTransition) {
		t.Errorf("できあがりのあと: %v", err)
	}
}

func TestCancel(t *testing.T) {
	o := Order{Kitchen: KitchenCooking}
	if served, err := o.Cancel(false, ""); err != nil || served || o.Kitchen != KitchenCancelled {
		t.Fatalf("受け渡し前: %v %v", served, err)
	}
	if _, err := o.Cancel(true, "x"); !errors.Is(err, ErrTransition) {
		t.Errorf("二重の取り消し: %v", err)
	}
	s := Order{Kitchen: KitchenServed}
	if _, err := s.Cancel(false, "x"); !errors.Is(err, ErrForbidden) {
		t.Errorf("担当は受け渡し済みを取り消せない: %v", err)
	}
	if _, err := s.Cancel(true, ""); !errors.Is(err, ErrReasonNeeded) {
		t.Errorf("理由: %v", err)
	}
	if served, err := s.Cancel(true, "打ち間違い"); err != nil || !served {
		t.Fatalf("店長の訂正: %v %v", served, err)
	}
}

func TestBusinessDayAndNumber(t *testing.T) {
	// UTC 15:30 は日本時間の翌日 0:30
	d := BusinessDay(time.Date(2027, 11, 2, 15, 30, 0, 0, time.UTC))
	if d.Format("2006-01-02") != "2027-11-03" {
		t.Errorf("営業日: %s", d)
	}
	for seq, want := range map[int]int{1: 1, 999: 999, 1000: 1, 1001: 2} {
		if CallNumber(seq) != want {
			t.Errorf("%d → %d", seq, CallNumber(seq))
		}
	}
}

func TestMobileStateOf(t *testing.T) {
	two := 2
	cases := []struct {
		st     ShopStatus
		en, gp bool
		q      int
		lim    *int
		want   MobileState
	}{
		{ShopOpen, true, false, 5, nil, MobileAccepting},
		{ShopOpen, true, false, 1, &two, MobileAccepting},
		{ShopOpen, true, false, 2, &two, MobileQueueFull},
		{ShopOpen, false, false, 0, nil, MobilePaused},
		{ShopOpen, true, true, 0, nil, MobileGlobalPause},
		{ShopPreparing, true, false, 0, nil, MobileShopNotOpen},
		{ShopPaused, true, false, 0, nil, MobileShopNotOpen},
	}
	for i, c := range cases {
		if got := MobileStateOf(c.st, c.en, c.gp, c.q, c.lim); got != c.want {
			t.Errorf("%d: got %q want %q", i, got, c.want)
		}
	}
}

func TestCheckMobileQty(t *testing.T) {
	if CheckMobileQty(map[string]int{"a": 10, "b": 10}) != nil {
		t.Fatal("20 は通る")
	}
	if CheckMobileQty(map[string]int{"a": 11}) == nil || CheckMobileQty(map[string]int{"a": 10, "b": 10, "c": 1}) == nil ||
		CheckMobileQty(map[string]int{}) == nil || CheckMobileQty(map[string]int{"a": 0}) == nil {
		t.Fatal("上限を超えると拒む")
	}
}
