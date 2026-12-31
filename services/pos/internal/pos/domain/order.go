package domain

import (
	"errors"
	"time"
)

// 注文のエラー。
var (
	ErrTransition   = errors.New("pos: not allowed in this order status")
	ErrSoldOut      = errors.New("pos: some items are sold out")
	ErrShopClosed   = errors.New("pos: the shop is not accepting orders")
	ErrReasonNeeded = errors.New("pos: please enter a reason")
	ErrIDReused     = errors.New("pos: order ID is already used by another order")
)

// KitchenStatus は注文の調理の状態（21-FR-30）。
// 支払いはアプリの外で扱うので、注文は支払いの状態を持たない（SPEC-21 §1）。
type KitchenStatus string

const (
	KitchenReceived  KitchenStatus = "received"
	KitchenCooking   KitchenStatus = "cooking"
	KitchenReady     KitchenStatus = "ready"
	KitchenServed    KitchenStatus = "served"
	KitchenCancelled KitchenStatus = "cancelled"
)

// Open は受け渡し前で取り消されていないか（キッチンに出る注文）。
func (k KitchenStatus) Open() bool {
	return k == KitchenReceived || k == KitchenCooking || k == KitchenReady
}

// Source は注文の経路。
type Source string

const (
	SourceRegister Source = "register"
	SourceMobile   Source = "mobile"
)

// 1回の注文の上限（打ち間違い・いたずらの防止）。
const (
	MaxQtyPerItem  = 99
	MaxLinesPerOrd = 30
)

// Line は注文の明細（単価と名前は注文のときの値を写す。21-FR-14）。
type Line struct {
	Name         string
	UnitPrice    int
	Qty          int
	NeedsKitchen bool
	Done         bool
}

// Order は注文の状態だけを持つ値。遷移はこの型のメソッドだけが行う（21-FR-30）。
type Order struct {
	Kitchen KitchenStatus
	Total   int
	Lines   []Line
}

// Total は明細の合計の金額（メニューの価格から。売上の集計に使う。21-FR-34）。
func Total(lines []Line) int {
	t := 0
	for _, l := range lines {
		t += l.UnitPrice * l.Qty
	}
	return t
}

// NeedsKitchen は調理の要る明細があるか。
func NeedsKitchen(lines []Line) bool {
	for _, l := range lines {
		if l.NeedsKitchen {
			return true
		}
	}
	return false
}

// InitialKitchen は確定したときの調理の状態（21-FR-23）。調理の要る明細がなければ、すぐにできあがり。
// 店舗の設定で即時の完了を許していれば、受け渡し済みにする。
func InitialKitchen(lines []Line, autoServe bool) KitchenStatus {
	if NeedsKitchen(lines) {
		return KitchenReceived
	}
	if autoServe {
		return KitchenServed
	}
	return KitchenReady
}

// Advance は調理の状態を進める。受付から直接できあがり・受け渡しにもできる（調理の短い店）。
func (o *Order) Advance(to KitchenStatus) error {
	next := map[KitchenStatus]KitchenStatus{KitchenReceived: KitchenCooking, KitchenCooking: KitchenReady, KitchenReady: KitchenServed}
	allowed := next[o.Kitchen] == to ||
		(o.Kitchen == KitchenReceived && to == KitchenReady) ||
		(o.Kitchen == KitchenCooking && to == KitchenServed) ||
		(o.Kitchen == KitchenReceived && to == KitchenServed)
	if !allowed {
		return ErrTransition
	}
	o.Kitchen = to
	return nil
}

// Revert は調理の状態を1つ戻す（押し間違いの訂正。21-FR-41）。
func (o *Order) Revert() (KitchenStatus, error) {
	prev := map[KitchenStatus]KitchenStatus{KitchenCooking: KitchenReceived, KitchenReady: KitchenCooking, KitchenServed: KitchenReady}
	p, ok := prev[o.Kitchen]
	if !ok {
		return "", ErrTransition
	}
	if p == KitchenCooking && !NeedsKitchen(o.Lines) {
		return "", ErrTransition // 調理のない注文は、できあがりより前に戻さない
	}
	o.Kitchen = p
	return p, nil
}

// MarkLine は明細に「できた」を付ける・外す。調理の要る明細がすべてできたら、できあがりにする（21-FR-41）。
// 返り値はできあがりにしたか。
func (o *Order) MarkLine(i int, done bool) (bool, error) {
	if i < 0 || i >= len(o.Lines) || !o.Lines[i].NeedsKitchen {
		return false, ErrInvalid
	}
	if o.Kitchen != KitchenReceived && o.Kitchen != KitchenCooking {
		return false, ErrTransition
	}
	o.Lines[i].Done = done
	if done && o.Kitchen == KitchenReceived {
		o.Kitchen = KitchenCooking
	}
	for _, l := range o.Lines {
		if l.NeedsKitchen && !l.Done {
			return false, nil
		}
	}
	o.Kitchen = KitchenReady
	return true, nil
}

// Cancel は注文を取り消す（21-FR-24）。受け渡し前は担当ができる。
// 受け渡し済み（打ち間違いの訂正）は店長と理由が要る。返り値は受け渡し済みの注文を取り消したか（操作履歴に残す）。
func (o *Order) Cancel(manager bool, reason string) (bool, error) {
	served := o.Kitchen == KitchenServed
	if !o.Kitchen.Open() && !served {
		return false, ErrTransition
	}
	if served {
		if !manager {
			return false, ErrForbidden
		}
		if reason == "" {
			return false, ErrReasonNeeded
		}
	}
	o.Kitchen = KitchenCancelled
	return served, nil
}

// JST は営業日を決める日本時間。
var JST = time.FixedZone("Asia/Tokyo", 9*60*60)

// BusinessDay は営業日（日本時間の日付）。
func BusinessDay(t time.Time) time.Time {
	y, m, d := t.In(JST).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// CallNumber は営業日の通し番号から呼び出し番号（1〜999）を出す（21-FR-23）。
func CallNumber(seq int) int { return (seq-1)%999 + 1 }
