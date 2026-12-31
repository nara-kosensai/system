package app

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// モバイルオーダーと Push 通知（SPEC-21 §3-6。21-FR-50〜57）。
// 来場者はログインしない。注文は来場者の端末が作る秘密のトークン（128ビット以上）で見る。
// サーバーはトークンと端末の ID を SHA-256 のハッシュでだけ持つ。支払いはアプリの外で扱う。

// MobileStore はモバイルオーダーの永続化（Store とは別に Service に渡す）。
type MobileStore interface {
	ShopByCode(ctx context.Context, code string) (*Shop, error)
	// MobilePaused は委員会が全店舗のモバイルの受付を止めているか（settings の pos.mobile_paused）。
	MobilePaused(ctx context.Context) (bool, error)
	SetMobilePaused(ctx context.Context, paused bool) error
	// Waiting は営業日の調理を待つ注文（受付・調理中）の件数。beforeSeq > 0 ならその番号より前だけ数える。
	Waiting(ctx context.Context, shop uuid.UUID, day time.Time, beforeSeq int) (int, error)
	// OpenByDevice は端末の営業日の未受け取り（受付・調理中・できあがり）の注文の件数。
	OpenByDevice(ctx context.Context, device []byte, day time.Time) (int, error)
	// OrderByToken はトークンのハッシュから注文を返す（店舗の名前・コードつき）。
	OrderByToken(ctx context.Context, hash []byte) (*Order, *Shop, error)
	// RateHit は key の窓の回数を1つ増やして返す。
	RateHit(ctx context.Context, key string, window time.Time) (int, error)
	// StaleMobile は before より前に作られ、受け取られていない（受付・できあがり）モバイルの注文。
	StaleMobile(ctx context.Context, shop uuid.UUID, before time.Time) ([]uuid.UUID, error)

	InsertPushSub(ctx context.Context, p PushSub) error // 同じ endpoint は上書き
	CountPushSubs(ctx context.Context, order uuid.UUID) (int, error)
	// PushTargets は注文の、まだできあがりを送っていない購読。
	PushTargets(ctx context.Context, order uuid.UUID) ([]PushTarget, error)
	// ClaimReminders は before より前にできあがり、まだ受け取られず、もう一度の通知をしていない購読に
	// 印（reminded_at = now）を付けて返す。複数のレプリカが同時に呼んでも1回だけ返す。
	ClaimReminders(ctx context.Context, before, now time.Time, limit int) ([]PushTarget, error)
	MarkPush(ctx context.Context, id uuid.UUID, notified time.Time) error
	DeletePushSub(ctx context.Context, id uuid.UUID) error
	// CleanupPush は before より前に受け渡し・取り消しになった注文の購読を消す。
	CleanupPush(ctx context.Context, before time.Time) error
}

// PushSub は来場者の Push の購読（ブラウザの PushSubscription）。
type PushSub struct {
	ID       uuid.UUID
	OrderID  uuid.UUID
	Endpoint string
	P256dh   string
	Auth     string
	At       time.Time
}

// PushTarget は送る先と、通知の中身に使う注文の情報。
type PushTarget struct {
	Sub      PushSub
	Kitchen  domain.KitchenStatus
	Number   int
	ShopName string
	ShopCode string
}

// PushSender は Web Push を送る（VAPID。platform/webpush を包む）。
type PushSender interface {
	PublicKey() string
	Validate(p PushSub) error
	// Send は送る。購読が無効（404・410）なら ErrPushGone。
	Send(ctx context.Context, p PushSub, payload []byte, topic string) error
}

// ErrPushGone は購読が無効になった。購読を消す。
var ErrPushGone = errors.New("pos: push subscription is invalid")

// OutboxPublisher は業務と同じトランザクションでイベントを書く（platform/outbox）。
type OutboxPublisher interface {
	Publish(ctx context.Context, topic string, aggregateID uuid.UUID, payload any) error
}

// TopicOrderReady はモバイルの注文ができあがったときのアウトボックスのトピック。
const TopicOrderReady = "pos.order.ready"

// MobileMenu は来場者のメニュー（21-FR-50）。価格を出す。
type MobileMenu struct {
	Shop       Shop
	State      domain.MobileState
	Waiting    int
	Categories []Category
	Products   []Product
	PushKey    string // 空なら Push は使えない
}

// PublicOrder は来場者に見せる注文（担当者の名前などは出さない）。
type PublicOrder struct {
	ShopCode    string
	ShopName    string
	Number      int
	Kitchen     domain.KitchenStatus
	Items       []OrderItem
	Total       int
	Ahead       int // 前に N 組（受付・調理中のときだけ）
	Cancellable bool
	CreatedAt   time.Time
	ReadyAt     *time.Time
}

// MobileOrderInput は来場者の注文の入力。
type MobileOrderInput struct {
	ID       uuid.UUID // 端末で作る（冪等）
	Token    string    // 端末で作る秘密の値（base64url で16〜64バイト）
	DeviceID string    // 端末で作って保存しておく乱数（16〜128文字）
	Lines    []LineInput
}

// 来場者の注文の頻度の上限（21-FR-56）。学校の Wi-Fi で IP を共有することがあるので、IP の上限は緩くする。
const (
	mobileRateWindow    = 10 * time.Minute
	mobileRatePerIP     = 40
	mobileRatePerDevice = 6
)

// HashSecret はトークン・端末の ID のハッシュ。
func HashSecret(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

func validToken(t string) bool {
	b, err := base64.RawURLEncoding.DecodeString(t)
	return err == nil && len(b) >= 16 && len(b) <= 64
}

func validDevice(d string) bool {
	if len(d) < 16 || len(d) > 128 {
		return false
	}
	for _, c := range d {
		if c < 0x21 || c > 0x7e {
			return false
		}
	}
	return true
}

func (s *Service) shopByCode(ctx context.Context, code string) (*Shop, error) {
	c, err := domain.NormalizeCode(code)
	if err != nil {
		return nil, domain.ErrNotFound
	}
	return s.Mobile.ShopByCode(ctx, c)
}

func (s *Service) mobileState(ctx context.Context, sh *Shop, day time.Time) (domain.MobileState, int, error) {
	paused, err := s.Mobile.MobilePaused(ctx)
	if err != nil {
		return "", 0, err
	}
	waiting, err := s.Mobile.Waiting(ctx, sh.ID, day, 0)
	if err != nil {
		return "", 0, err
	}
	return domain.MobileStateOf(sh.Status, sh.MobileEnabled, paused, waiting, sh.MobileQueueLimit), waiting, nil
}

// Menu は来場者のメニュー（ログインなし）。準備中の店舗も見せない。
func (s *Service) Menu(ctx context.Context, code string) (*MobileMenu, error) {
	sh, err := s.shopByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	if sh.Status == domain.ShopPreparing {
		return nil, domain.ErrNotFound
	}
	st, waiting, err := s.mobileState(ctx, sh, domain.BusinessDay(s.Clock.Now()))
	if err != nil {
		return nil, err
	}
	cats, err := s.Store.Categories(ctx, sh.ID)
	if err != nil {
		return nil, err
	}
	all, err := s.Store.Products(ctx, sh.ID)
	if err != nil {
		return nil, err
	}
	m := &MobileMenu{Shop: *sh, State: st, Waiting: waiting, Categories: cats, Products: []Product{}}
	for _, p := range all {
		if p.Visible && p.Mobile {
			m.Products = append(m.Products, p)
		}
	}
	if s.Push != nil {
		m.PushKey = s.Push.PublicKey()
	}
	return m, nil
}

// CreateMobileOrder は来場者の注文を受け付ける（21-FR-50・51・55・56）。同じ ID の再送は同じ注文を返す。
func (s *Service) CreateMobileOrder(ctx context.Context, ip, code string, in MobileOrderInput) (*PublicOrder, bool, error) {
	if in.ID == uuid.Nil || !validToken(in.Token) || !validDevice(in.DeviceID) || len(in.Lines) == 0 ||
		len(in.Lines) > domain.MaxLinesPerOrd {
		return nil, false, domain.ErrInvalid
	}
	sh, err := s.shopByCode(ctx, code)
	if err != nil {
		return nil, false, err
	}
	token, device := HashSecret(in.Token), HashSecret(in.DeviceID)
	view := func(o *Order) (*PublicOrder, error) { return s.publicView(ctx, o, sh) }
	if prev, err := s.replay(ctx, sh.ID, in.ID); prev != nil || err != nil {
		if err != nil {
			return nil, false, err
		}
		if string(prev.TokenHash) != string(token) {
			return nil, false, domain.ErrIDReused
		}
		v, err := view(prev)
		return v, false, err
	}
	now := s.Clock.Now()
	win := now.Truncate(mobileRateWindow)
	for key, max := range map[string]int{
		"pos.mobile.ip:" + ip:                          mobileRatePerIP,
		"pos.mobile.dev:" + hex.EncodeToString(device): mobileRatePerDevice,
	} {
		n, err := s.Mobile.RateHit(ctx, key, win)
		if err != nil {
			return nil, false, err
		}
		if n > max {
			return nil, false, domain.ErrRateLimited
		}
	}
	var o *Order
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		var err error
		o, err = s.placeOrder(ctx, sh.ID, NewOrder{ID: in.ID, Lines: in.Lines}, place{
			src: domain.SourceMobile, actor: "mobile", token: token, deviceHash: device,
			check: func(ctx context.Context, locked *Shop, day time.Time) error {
				st, _, err := s.mobileState(ctx, locked, day)
				if err != nil {
					return err
				}
				if st != domain.MobileAccepting {
					return domain.MobileClosedError{State: st}
				}
				open, err := s.Mobile.OpenByDevice(ctx, device, day)
				if err != nil {
					return err
				}
				if open >= domain.MobileMaxOpen {
					return domain.ErrTooManyOpen
				}
				return nil
			},
		})
		if err != nil {
			return err
		}
		if o.Kitchen == domain.KitchenReady {
			return s.notifyReady(ctx, o)
		}
		return nil
	})
	if errors.Is(err, domain.ErrIDReused) {
		return s.CreateMobileOrder(ctx, ip, code, in) // 同時の再送。先に入ったほうを返す
	}
	if err != nil {
		return nil, false, err
	}
	v, err := view(o)
	return v, true, err
}

// MobileOrder はトークンから来場者の注文を返す（21-FR-52）。
func (s *Service) MobileOrder(ctx context.Context, token string) (*PublicOrder, error) {
	o, sh, err := s.orderByToken(ctx, token)
	if err != nil {
		return nil, err
	}
	return s.publicView(ctx, o, sh)
}

// MobileOrderShop はトークンの注文の店舗と、購読の鍵（ハッシュの先頭）を返す（SSE 用）。
func (s *Service) MobileOrderShop(ctx context.Context, token string) (uuid.UUID, uuid.UUID, error) {
	o, _, err := s.orderByToken(ctx, token)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	key, _ := uuid.FromBytes(o.TokenHash[:16])
	return o.ShopID, key, nil
}

func (s *Service) orderByToken(ctx context.Context, token string) (*Order, *Shop, error) {
	if !validToken(token) {
		return nil, nil, domain.ErrNotFound
	}
	return s.Mobile.OrderByToken(ctx, HashSecret(token))
}

func (s *Service) publicView(ctx context.Context, o *Order, sh *Shop) (*PublicOrder, error) {
	v := &PublicOrder{ShopCode: sh.Code, ShopName: sh.Name, Number: o.Number, Kitchen: o.Kitchen, Items: o.Items,
		Total: o.Total, Cancellable: domain.MobileCancellable(o.Kitchen), CreatedAt: o.CreatedAt, ReadyAt: o.ReadyAt}
	if o.Kitchen == domain.KitchenReceived || o.Kitchen == domain.KitchenCooking {
		n, err := s.Mobile.Waiting(ctx, o.ShopID, o.BusinessDay, o.Seq)
		if err != nil {
			return nil, err
		}
		v.Ahead = n
	}
	return v, nil
}

// CancelMobileOrder は来場者が調理の始まる前の自分の注文を取り消す（21-FR-57）。在庫を戻す。
func (s *Service) CancelMobileOrder(ctx context.Context, token string) (*PublicOrder, error) {
	o, sh, err := s.orderByToken(ctx, token)
	if err != nil {
		return nil, err
	}
	o, err = s.apply(ctx, o.ShopID, o.ID, func(context.Context) (domain.Access, error) { return domain.Access{}, nil },
		func(ctx context.Context, _ domain.Access, _ *Shop, o *Order, d *domain.Order, now time.Time) error {
			if !domain.MobileCancellable(o.Kitchen) {
				return domain.ErrTransition
			}
			if _, err := d.Cancel(false, ""); err != nil {
				return err
			}
			stamp(o, domain.KitchenCancelled, now)
			if err := s.restock(ctx, o, "mobile", now); err != nil {
				return err
			}
			return s.Store.InsertOrderEvent(ctx, o.ID, OrderEvent{Kind: "cancelled", Actor: "mobile", At: now})
		})
	if err != nil {
		return nil, err
	}
	return s.publicView(ctx, o, sh)
}

// CancelStaleMobile は受け取られないまま一定時間たったモバイルの注文を一括で取り消す（21-FR-56。担当）。
func (s *Service) CancelStaleMobile(ctx context.Context, a Actor, shop uuid.UUID, olderThan time.Duration) (int, error) {
	if olderThan <= 0 {
		olderThan = domain.MobileStaleAfter
	}
	if olderThan < 5*time.Minute {
		return 0, domain.ErrInvalid
	}
	if _, err := s.need(ctx, a, shop, canOperate); err != nil {
		return 0, err
	}
	ids, err := s.Mobile.StaleMobile(ctx, shop, s.Clock.Now().Add(-olderThan))
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		_, err := s.mutate(ctx, a, shop, id, canOperate, func(ctx context.Context, _ domain.Access, _ *Shop, o *Order, d *domain.Order, now time.Time) error {
			if o.Kitchen != domain.KitchenReceived && o.Kitchen != domain.KitchenReady {
				return domain.ErrTransition // その間に調理が始まった
			}
			if _, err := d.Cancel(false, ""); err != nil {
				return err
			}
			stamp(o, domain.KitchenCancelled, now)
			if err := s.restock(ctx, o, a.ref(), now); err != nil {
				return err
			}
			return s.Store.InsertOrderEvent(ctx, o.ID, OrderEvent{Kind: "cancelled", Actor: a.ref(), At: now,
				Detail: map[string]any{"reason": "stale"}})
		})
		if errors.Is(err, domain.ErrTransition) {
			continue
		}
		if err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// MobilePaused は委員会の全店舗の受付の停止を返す。
func (s *Service) MobilePaused(ctx context.Context, a Actor) (bool, error) {
	if !a.Committee {
		return false, domain.ErrForbidden
	}
	return s.Mobile.MobilePaused(ctx)
}

// SetMobilePaused は委員会が全店舗のモバイルの受付をまとめて止める・再開する（21-FR-55）。
func (s *Service) SetMobilePaused(ctx context.Context, a Actor, paused bool) error {
	if !a.Committee {
		return domain.ErrForbidden
	}
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Mobile.SetMobilePaused(ctx, paused); err != nil {
			return err
		}
		return s.record(ctx, a, "pos.mobile.pause", "pos_mobile", "global", map[string]any{"paused": paused})
	})
}

// SubscribePush は来場者の注文にできあがりの Push を結びつける（21-FR-53）。できあがり済みならすぐ送る。
func (s *Service) SubscribePush(ctx context.Context, token string, p PushSub) error {
	if s.Push == nil {
		return domain.ErrPushOff
	}
	o, _, err := s.orderByToken(ctx, token)
	if err != nil {
		return err
	}
	if !o.Kitchen.Open() {
		return domain.ErrTransition
	}
	if err := s.Push.Validate(p); err != nil {
		return domain.ErrInvalid
	}
	p.ID, p.OrderID, p.At = s.IDs.New(), o.ID, s.Clock.Now()
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		n, err := s.Mobile.CountPushSubs(ctx, o.ID)
		if err != nil {
			return err
		}
		if n >= domain.MobileMaxPushSubs {
			return domain.ErrTooManyOpen
		}
		if err := s.Mobile.InsertPushSub(ctx, p); err != nil {
			return err
		}
		if o.Kitchen == domain.KitchenReady {
			return s.notifyReady(ctx, o)
		}
		return nil
	})
}

// notifyReady はモバイルの注文のできあがりの Push を予約する（コミットしたら送る）。
func (s *Service) notifyReady(ctx context.Context, o *Order) error {
	if o.Source != domain.SourceMobile || s.Outbox == nil || s.Push == nil {
		return nil
	}
	return s.Outbox.Publish(ctx, TopicOrderReady, o.ID, map[string]string{"order": o.ID.String()})
}

type pushPayload struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Tag   string `json:"tag"`
	URL   string `json:"url"`
}

// payload は通知の中身。店名と番号だけ（21-FR-53）。
func payload(t PushTarget, again bool) ([]byte, string) {
	body := fmt.Sprintf("%d 番ができあがりました", t.Number)
	if again {
		body = fmt.Sprintf("%d 番ができあがっています。お受け取りください", t.Number)
	}
	tag := "pos-" + strings.ReplaceAll(t.Sub.OrderID.String(), "-", "")[:24]
	b, _ := json.Marshal(pushPayload{Title: t.ShopName, Body: body, Tag: tag, URL: "/m/" + t.ShopCode})
	return b, tag
}

// SendReady はできあがりの Push を送る（アウトボックスの購読者から呼ぶ）。送れなかった購読は、もう一度の通知に任せる。
func (s *Service) SendReady(ctx context.Context, order uuid.UUID) error {
	if s.Push == nil {
		return nil
	}
	targets, err := s.Mobile.PushTargets(ctx, order)
	if err != nil {
		return err
	}
	for _, t := range targets {
		if t.Kitchen != domain.KitchenReady {
			return nil // 送る前に受け渡し・取り消しになった
		}
		s.sendOne(ctx, t, false)
	}
	return nil
}

func (s *Service) sendOne(ctx context.Context, t PushTarget, again bool) {
	b, topic := payload(t, again)
	err := s.Push.Send(ctx, t.Sub, b, topic)
	if errors.Is(err, ErrPushGone) {
		_ = s.Mobile.DeletePushSub(ctx, t.Sub.ID)
		return
	}
	if err != nil {
		return
	}
	if !again {
		now := s.Clock.Now()
		_ = s.Mobile.MarkPush(ctx, t.Sub.ID, now)
	}
}

// SendReminders は、できあがりから一定時間受け取られない注文にもう一度だけ知らせる（21-FR-54）。定期的に呼ぶ。
func (s *Service) SendReminders(ctx context.Context) (int, error) {
	if s.Push == nil {
		return 0, nil
	}
	now := s.Clock.Now()
	// 先に印を付ける（送れなくても繰り返さない。1回だけ）
	due, err := s.Mobile.ClaimReminders(ctx, now.Add(-domain.MobileRemindAfter), now, 100)
	if err != nil {
		return 0, err
	}
	for _, t := range due {
		s.sendOne(ctx, t, true)
	}
	return len(due), nil
}
