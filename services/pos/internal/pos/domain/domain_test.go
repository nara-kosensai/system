package domain

import (
	"errors"
	"testing"
)

func TestAccess(t *testing.T) {
	cases := []struct {
		a                     Access
		read, operate, manage bool
	}{
		{Access{}, false, false, false},
		{Access{Role: RoleStaff}, true, true, false},
		{Access{Role: RoleManager}, true, true, true},
		{Access{Committee: true}, true, true, true},
	}
	for _, c := range cases {
		if c.a.CanRead() != c.read || c.a.CanOperate() != c.operate || c.a.CanManage() != c.manage {
			t.Errorf("%+v: read=%v operate=%v manage=%v", c.a, c.a.CanRead(), c.a.CanOperate(), c.a.CanManage())
		}
	}
}

func TestCheckLock(t *testing.T) {
	locks := Locks{LockPrices}
	if err := (Access{Role: RoleManager}).CheckLock(locks, LockPrices); !errors.Is(err, ErrLocked) {
		t.Errorf("店長は固定した価格を変えられない: %v", err)
	}
	if err := (Access{Role: RoleManager}).CheckLock(locks, LockProducts); err != nil {
		t.Errorf("固定していない項目: %v", err)
	}
	if err := (Access{Committee: true}).CheckLock(locks, LockPrices); err != nil {
		t.Errorf("委員会は固定を越えられる: %v", err)
	}
}

func TestNormalizeCode(t *testing.T) {
	ok := map[string]string{"4s-yakisoba": "4s-yakisoba", " AB ": "ab"}
	for in, want := range ok {
		if got, err := NormalizeCode(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"a", "-ab", "ab-", "焼きそば", "a_b", "abcdefghijabcdefghijabcdefghijabc"} {
		if _, err := NormalizeCode(in); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q は不正: %v", in, err)
		}
	}
}

func TestNormalizeName(t *testing.T) {
	if n, err := NormalizeName("  焼きそば ", 10); err != nil || n != "焼きそば" {
		t.Errorf("%q %v", n, err)
	}
	if _, err := NormalizeName("   ", 10); !errors.Is(err, ErrInvalid) {
		t.Error("空は不正")
	}
	if _, err := NormalizeName("あいうえおかきくけこさ", 10); !errors.Is(err, ErrInvalid) {
		t.Error("長すぎ（文字数で数える）")
	}
}

func TestCheckPrice(t *testing.T) {
	for _, p := range []int{0, 300, MaxPrice} {
		if CheckPrice(p) != nil {
			t.Errorf("%d は正しい", p)
		}
	}
	for _, p := range []int{-1, MaxPrice + 1} {
		if CheckPrice(p) == nil {
			t.Errorf("%d は不正", p)
		}
	}
}

func TestCheckManualAdjust(t *testing.T) {
	cases := []struct {
		r     StockReason
		delta int
		ok    bool
	}{
		{StockRestock, 10, true},
		{StockRestock, -1, false},
		{StockWaste, -3, true},
		{StockWaste, 3, false},
		{StockCorrect, -3, true},
		{StockCorrect, 3, true},
		{StockCorrect, 0, false},
		{StockOrder, -1, false},
		{StockCancel, 1, false},
	}
	for _, c := range cases {
		if err := CheckManualAdjust(c.r, c.delta); (err == nil) != c.ok {
			t.Errorf("%s %d: %v", c.r, c.delta, err)
		}
	}
}

func TestApplyStock(t *testing.T) {
	n := 3
	if v, so, err := ApplyStock(&n, -2); err != nil || v != 1 || so {
		t.Errorf("3-2: %d %v %v", v, so, err)
	}
	if v, so, err := ApplyStock(&n, -3); err != nil || v != 0 || !so {
		t.Errorf("0 で自動の品切れ: %d %v %v", v, so, err)
	}
	if _, _, err := ApplyStock(&n, -4); !errors.Is(err, ErrStockShort) {
		t.Errorf("足りない: %v", err)
	}
	if _, _, err := ApplyStock(nil, 1); !errors.Is(err, ErrNotCounting) {
		t.Errorf("数えない商品: %v", err)
	}
}

func TestDeviceAccess(t *testing.T) {
	reg, kit, disp := Access{Device: PurposeRegister}, Access{Device: PurposeKitchen}, Access{Device: PurposeDisplay}
	if !reg.CanOperate() || !kit.CanOperate() || disp.CanOperate() || !disp.CanRead() {
		t.Fatal("端末の立場")
	}
	if reg.CanManage() || kit.CanManage() {
		t.Fatal("端末は管理できない")
	}
	if c, ok := NormalizePairingCode("１２３-456"); !ok || c != "123456" {
		t.Fatal(c)
	}
	if _, ok := NormalizePairingCode("12345a"); ok {
		t.Fatal("数字以外")
	}
}

// TestDirectoryRole は所属（SPEC-10 の membership）の役割から、店舗の役割を決める（21-FR-02）。
// 代表者は店長。販売・調理・食材の担当は担当。どれもなければ担当なし。
func TestDirectoryRole(t *testing.T) {
	for _, tc := range []struct {
		name  string
		roles []string
		want  Role
	}{
		{"代表者は店長", []string{"representative"}, RoleManager},
		{"店長の役割があれば、担当の役割より店長", []string{"seller", "representative"}, RoleManager},
		{"販売は担当", []string{"seller"}, RoleStaff},
		{"調理と食材は担当", []string{"cook", "ingredient_manager"}, RoleStaff},
		{"出演・一般だけなら担当なし", []string{"performer", "member"}, RoleNone},
		{"所属がなければ担当なし", nil, RoleNone},
	} {
		if got := DirectoryRole(tc.roles...); got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}
