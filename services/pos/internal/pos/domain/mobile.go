package domain

import (
	"errors"
	"time"
)

// モバイルオーダーのエラー（21-FR-55・56）。
var (
	// ErrMobileClosed はモバイルの注文を受け付けていない。理由は MobileState で返す
	ErrMobileClosed = errors.New("pos: mobile orders are not being accepted now")
	ErrRateLimited  = errors.New("pos: too many orders; please wait a moment")
	ErrTooManyOpen  = errors.New("pos: too many unreceived orders")
	ErrPushOff      = errors.New("pos: push notifications are unavailable")
)

// モバイルオーダーの上限（21-FR-56）。
const (
	MobileMaxQtyPerItem = 10
	MobileMaxQtyTotal   = 20
	MobileMaxOpen       = 3                // 同じ端末の未受け取りの注文
	MobileStaleAfter    = 30 * time.Minute // 担当が一括で取り消せる未受け取りの注文
	MobileRemindAfter   = 3 * time.Minute  // できあがりのもう一度の通知（21-FR-54）
	MobileMaxPushSubs   = 3                // 1つの注文の Push の購読
)

// MobileState はモバイルの受付の状態（21-FR-55）。空なら受け付けている。
type MobileState string

const (
	MobileAccepting   MobileState = ""
	MobileShopNotOpen MobileState = "closed"     // 店舗が営業中でない
	MobilePaused      MobileState = "paused"     // 店舗が受付を止めた
	MobileGlobalPause MobileState = "global"     // 委員会が全店舗の受付を止めた
	MobileQueueFull   MobileState = "queue_full" // 待ちの件数が上限に達した（下がれば自動で再開）
)

// MobileStateOf は受付の状態を決める。queue は調理を待つ注文（受付・調理中）の件数、limit は上限（nil なら無制限）。
func MobileStateOf(status ShopStatus, enabled, globalPaused bool, queue int, limit *int) MobileState {
	switch {
	case status != ShopOpen:
		return MobileShopNotOpen
	case globalPaused:
		return MobileGlobalPause
	case !enabled:
		return MobilePaused
	case limit != nil && *limit > 0 && queue >= *limit:
		return MobileQueueFull
	}
	return MobileAccepting
}

// MobileClosedError は受け付けていない理由つきのエラー（errors.Is(err, ErrMobileClosed) が真）。
type MobileClosedError struct{ State MobileState }

func (e MobileClosedError) Error() string {
	return ErrMobileClosed.Error() + " (" + string(e.State) + ")"
}
func (e MobileClosedError) Is(target error) bool { return target == ErrMobileClosed }

// CheckMobileQty はモバイルの注文の品数の上限を確かめる（同じ商品はまとめた数で）。
func CheckMobileQty(qty map[string]int) error {
	total := 0
	for _, n := range qty {
		if n < 1 || n > MobileMaxQtyPerItem {
			return ErrInvalid
		}
		total += n
	}
	if total < 1 || total > MobileMaxQtyTotal {
		return ErrInvalid
	}
	return nil
}

// MobileCancellable は来場者が自分で取り消せるか（調理が始まる前だけ。21-FR-57）。
func MobileCancellable(k KitchenStatus) bool { return k == KitchenReceived }
