// Package domain は模擬店のレジ（SPEC-21）の決まり。店舗・担当者・商品・在庫を扱う。
package domain

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

// エラー。API の応答への対応は internal/app が持つ。
var (
	ErrNotFound    = errors.New("pos: not found")
	ErrForbidden   = errors.New("pos: no permission for this shop's operation")
	ErrLocked      = errors.New("pos: items fixed by the committee cannot be changed")
	ErrConflict    = errors.New("pos: someone else changed it first")
	ErrInvalid     = errors.New("pos: invalid input")
	ErrCodeTaken   = errors.New("pos: this shop code is already in use")
	ErrStockShort  = errors.New("pos: not enough stock")
	ErrNotCounting = errors.New("pos: stock is not tracked for this product")
	ErrInUse       = errors.New("pos: products with orders cannot be deleted; hide them instead")
	ErrNoNotice    = errors.New("pos: no approved sales notice for this shop's participation")
	// ErrStepUp は重い操作に再認証（Kosensai ID の max_age・acr）が要るとき（21-FR-92）
	ErrStepUp = errors.New("pos: please verify your identity again")
	// ErrDirectoryMember は担当が参加の所属（SPEC-10）で決まっていて、店舗の名簿では外せないとき（21-FR-02）
	ErrDirectoryMember = errors.New("pos: this person's role comes from the directory (SPEC-10); change it there")
)

// DirectoryRole は参加の所属（SPEC-10 の役割）から店舗の役割を決める（21-FR-02）。
// 代表者は店長、販売従事者・調理従事者・食材管理者は担当。ほかの所属は担当ではない。
func DirectoryRole(membershipRoles ...string) Role {
	role := RoleNone
	for _, r := range membershipRoles {
		switch r {
		case "representative":
			return RoleManager
		case "seller", "cook", "ingredient_manager":
			role = RoleStaff
		}
	}
	return role
}

// ShopStatus は店舗の状態（21-FR-01）。
type ShopStatus string

const (
	ShopPreparing ShopStatus = "preparing"
	ShopOpen      ShopStatus = "open"
	ShopPaused    ShopStatus = "paused"
	ShopClosed    ShopStatus = "closed"
)

// Valid は値が状態の1つか。
func (s ShopStatus) Valid() bool {
	switch s {
	case ShopPreparing, ShopOpen, ShopPaused, ShopClosed:
		return true
	}
	return false
}

// Role は店舗での役割（21-FR-02）。
type Role string

const (
	RoleNone    Role = ""
	RoleStaff   Role = "staff"
	RoleManager Role = "manager"
)

// Valid は値が役割の1つか（RoleNone は含まない）。
func (r Role) Valid() bool { return r == RoleStaff || r == RoleManager }

// Lock は委員会が固定できる項目（21-FR-72）。
type Lock string

const (
	LockPrices   Lock = "prices"   // 既存の商品の価格
	LockProducts Lock = "products" // 商品・カテゴリの追加と削除
	LockMobile   Lock = "mobile"   // モバイルオーダーの受付の切り替え
)

// ValidLock は値が固定できる項目の1つか。
func ValidLock(l Lock) bool { return l == LockPrices || l == LockProducts || l == LockMobile }

// Locks は固定した項目の集まり。
type Locks []Lock

// Has は l が固定されているか。
func (ls Locks) Has(l Lock) bool {
	for _, x := range ls {
		if x == l {
			return true
		}
	}
	return false
}

// Access は、ある店舗に対する操作者の立場。
type Access struct {
	Role      Role // 店舗の担当・店長。担当でなければ RoleNone
	Committee bool // 委員会（模擬店部・管理者）。全店舗で店長と同じことができる（21-FR-71）
	// Device は共用端末の用途（端末で来た要求だけ。21-FR-03）。端末は商品・価格・設定・売上を変えられない
	Device Purpose
}

// CanRead は店舗を見られるか。
func (a Access) CanRead() bool { return a.Committee || a.Role.Valid() || a.Device.Valid() }

// CanOperate はレジ・キッチン・品切れ・在庫の増減ができるか。呼び出し表示の端末はできない。
func (a Access) CanOperate() bool {
	return a.Committee || a.Role.Valid() || a.Device == PurposeRegister || a.Device == PurposeKitchen
}

// CanManage は商品・価格・設定・担当者を変えられるか。
func (a Access) CanManage() bool { return a.Committee || a.Role == RoleManager }

// CheckLock は、固定された項目を店長が変えようとしていないかを確かめる。委員会は固定を越えて変えられる。
func (a Access) CheckLock(locks Locks, l Lock) error {
	if !a.Committee && locks.Has(l) {
		return ErrLocked
	}
	return nil
}

var codeRe = regexp.MustCompile(`^[a-z0-9-]{2,32}$`)

// NormalizeCode は店舗のコード（QR の URL に使う）を小文字にして確かめる。
func NormalizeCode(s string) (string, error) {
	c := strings.ToLower(strings.TrimSpace(s))
	if !codeRe.MatchString(c) || strings.HasPrefix(c, "-") || strings.HasSuffix(c, "-") {
		return "", ErrInvalid
	}
	return c, nil
}

// NormalizeName は名前（店名・商品名・カテゴリ名）の前後の空白を除き、長さを確かめる。
func NormalizeName(s string, max int) (string, error) {
	n := strings.TrimSpace(s)
	if n == "" || utf8.RuneCountInString(n) > max {
		return "", ErrInvalid
	}
	return n, nil
}

// MaxPrice は1品の価格の上限（円）。打ち間違いを防ぐ。
const MaxPrice = 100000

// CheckPrice は価格（税込みの円）を確かめる（21-FR-10）。
func CheckPrice(p int) error {
	if p < 0 || p > MaxPrice {
		return ErrInvalid
	}
	return nil
}

// MaxStock は残数の上限。
const MaxStock = 100000

// StockReason は残数を増減した理由（21-FR-13）。
type StockReason string

const (
	StockOrder   StockReason = "order"
	StockCancel  StockReason = "cancel"
	StockRestock StockReason = "restock"
	StockWaste   StockReason = "waste"
	StockCorrect StockReason = "correct"
)

// ManualReason は人が手で選べる理由か。
func (r StockReason) ManualReason() bool {
	return r == StockRestock || r == StockWaste || r == StockCorrect
}

// CheckManualAdjust は手での増減を確かめる。仕込みの追加は増やすだけ、廃棄は減らすだけ。
func CheckManualAdjust(r StockReason, delta int) error {
	if !r.ManualReason() || delta == 0 || delta > MaxStock || delta < -MaxStock {
		return ErrInvalid
	}
	if (r == StockRestock && delta < 0) || (r == StockWaste && delta > 0) {
		return ErrInvalid
	}
	return nil
}

// ApplyStock は残数に delta を足した結果と、品切れにするかを返す。数えない商品（stock が nil）はエラー。
// 結果が負になるなら ErrStockShort。0 になったら自動で品切れにする（21-FR-11）。
func ApplyStock(stock *int, delta int) (next int, soldOut bool, err error) {
	if stock == nil {
		return 0, false, ErrNotCounting
	}
	n := *stock + delta
	if n < 0 {
		return 0, false, ErrStockShort
	}
	if n > MaxStock {
		return 0, false, ErrInvalid
	}
	return n, n == 0, nil
}
