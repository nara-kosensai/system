package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/outbox"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/libs/go/platform/webpush"
	"github.com/fumikun/hr/services/pos/internal/api"
	pospg "github.com/fumikun/hr/services/pos/internal/pos/adapter/out/pg"
	posapp "github.com/fumikun/hr/services/pos/internal/pos/app"
	posdomain "github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// ---- モバイルオーダーと Push（SPEC-21 §3-6。段4）----

// posPush は platform/webpush を posapp.PushSender に合わせる。
type posPush struct{ s *webpush.Sender }

func (p posPush) PublicKey() string { return p.s.PublicKey() }

func (p posPush) Validate(s posapp.PushSub) error {
	return webpush.ValidateSubscription(webpush.Subscription{Endpoint: s.Endpoint, P256dh: s.P256dh, Auth: s.Auth})
}

func (p posPush) Send(ctx context.Context, s posapp.PushSub, payload []byte, topic string) error {
	err := p.s.Send(ctx, webpush.Subscription{Endpoint: s.Endpoint, P256dh: s.P256dh, Auth: s.Auth}, payload,
		webpush.Options{TTL: 30 * time.Minute, Urgency: "high", Topic: topic})
	if errors.Is(err, webpush.ErrGone) || errors.Is(err, webpush.ErrEndpoint) || errors.Is(err, webpush.ErrKeys) {
		return posapp.ErrPushGone
	}
	return err
}

// newPOSPush は VAPID の鍵があれば送る部品を作る。なければ nil（Push は使えない）。
func newPOSPush(key, subject string) (posapp.PushSender, error) {
	if key == "" {
		return nil, nil
	}
	s, err := webpush.NewSender(key, subject)
	if err != nil {
		return nil, err
	}
	return posPush{s}, nil
}

// posReadySubscriber はアウトボックスの pos.order.ready を受けて、できあがりの Push を送る。
type posReadySubscriber struct{ svc *posapp.Service }

func (posReadySubscriber) Name() string  { return "pos.push-ready" }
func (posReadySubscriber) Topic() string { return posapp.TopicOrderReady }

func (r posReadySubscriber) Handle(ctx context.Context, ev outbox.Event) error {
	var p struct {
		Order string `json:"order"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return nil // 壊れたイベントは捨てる
	}
	id, err := uuid.Parse(p.Order)
	if err != nil {
		return nil
	}
	return r.svc.SendReady(ctx, id)
}

// topicParticipationSuspended は、参加が停止になったこと（KOS が中継する。payload は {"participationId"}）。
const topicParticipationSuspended = "pos.participation.suspended"

// suspendedSubscriber は、参加が停止になった店舗を休止にする（21-FR-75）。
// 停止だけが届く（不採択は KOS の中継が落とす）。系の仕事なので system の ctx で動く。
type suspendedSubscriber struct{ svc *posapp.Service }

func (suspendedSubscriber) Name() string  { return "pos.shop.pause-on-suspended" }
func (suspendedSubscriber) Topic() string { return topicParticipationSuspended }

func (r suspendedSubscriber) Handle(ctx context.Context, ev outbox.Event) error {
	var p struct {
		ParticipationID uuid.UUID `json:"participationId"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil || p.ParticipationID == uuid.Nil {
		return nil // 壊れたイベントは捨てる
	}
	return r.svc.PauseForParticipation(tx.WithSystem(ctx), p.ParticipationID)
}

// posReminders は、できあがりから受け取られない注文にもう一度知らせる（21-FR-54）。ctx が終わるまで動く。
func posReminders(svc *posapp.Service, log *slog.Logger, every time.Duration) func(ctx context.Context) {
	return func(ctx context.Context) {
		for {
			if _, err := svc.SendReminders(ctx); err != nil && ctx.Err() == nil {
				log.WarnContext(ctx, "pos: もう一度の通知", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(every):
			}
		}
	}
}

func publicOrderDTO(o *posapp.PublicOrder) api.PosPublicOrder {
	items := make([]api.PosPublicOrderItem, 0, len(o.Items))
	for _, it := range o.Items {
		items = append(items, api.PosPublicOrderItem{Name: it.Name, UnitPrice: it.UnitPrice, Qty: it.Qty})
	}
	return api.PosPublicOrder{ShopCode: o.ShopCode, ShopName: o.ShopName, Number: o.Number,
		KitchenStatus: api.PosPublicOrderKitchenStatus(o.Kitchen), Items: items, Total: o.Total, Ahead: o.Ahead,
		Cancellable: o.Cancellable, CreatedAt: o.CreatedAt, ReadyAt: o.ReadyAt}
}

func (h *POSHandler) GetPosPublicMenu(ctx context.Context, req api.GetPosPublicMenuRequestObject) (api.GetPosPublicMenuResponseObject, error) {
	m, err := h.Svc.Menu(ctx, req.Code)
	if err != nil {
		return nil, err
	}
	out := api.PosPublicMenu{Accepting: m.State == posdomain.MobileAccepting, Waiting: m.Waiting,
		Categories: make([]api.PosCategory, 0, len(m.Categories)), Products: make([]api.PosPublicProduct, 0, len(m.Products))}
	out.Shop.Code, out.Shop.Name, out.Shop.Place = m.Shop.Code, m.Shop.Name, m.Shop.Place
	if m.State != posdomain.MobileAccepting {
		r := api.PosPublicMenuClosedReason(m.State)
		out.ClosedReason = &r
	}
	for i := range m.Categories {
		out.Categories = append(out.Categories, posCategoryDTO(&m.Categories[i]))
	}
	for _, p := range m.Products {
		out.Products = append(out.Products, api.PosPublicProduct{Id: p.ID, CategoryId: p.CategoryID, Name: p.Name,
			Price: p.Price, SoldOut: p.SoldOut, Allergens: posAllergensDTO(p.Allergens)})
	}
	out.Limits.PerItem, out.Limits.Total = posdomain.MobileMaxQtyPerItem, posdomain.MobileMaxQtyTotal
	if m.PushKey != "" {
		out.PushKey = &m.PushKey
	}
	return api.GetPosPublicMenu200JSONResponse(out), nil
}

func (h *POSHandler) CreatePosPublicOrder(ctx context.Context, req api.CreatePosPublicOrderRequestObject) (api.CreatePosPublicOrderResponseObject, error) {
	b := req.Body
	in := posapp.MobileOrderInput{ID: b.Id, Token: b.Token, DeviceID: b.DeviceId}
	for _, l := range b.Lines {
		in.Lines = append(in.Lines, posapp.LineInput{ProductID: l.ProductId, Qty: l.Qty})
	}
	o, created, err := h.Svc.CreateMobileOrder(ctx, h.actor(ctx).IP, req.Code, in)
	if err != nil {
		return nil, err
	}
	if !created {
		return api.CreatePosPublicOrder200JSONResponse(publicOrderDTO(o)), nil
	}
	return api.CreatePosPublicOrder201JSONResponse(publicOrderDTO(o)), nil
}

func (h *POSHandler) GetPosPublicOrder(ctx context.Context, req api.GetPosPublicOrderRequestObject) (api.GetPosPublicOrderResponseObject, error) {
	o, err := h.Svc.MobileOrder(ctx, req.Token)
	if err != nil {
		return nil, err
	}
	return api.GetPosPublicOrder200JSONResponse(publicOrderDTO(o)), nil
}

func (h *POSHandler) CancelPosPublicOrder(ctx context.Context, req api.CancelPosPublicOrderRequestObject) (api.CancelPosPublicOrderResponseObject, error) {
	o, err := h.Svc.CancelMobileOrder(ctx, req.Token)
	if err != nil {
		return nil, err
	}
	return api.CancelPosPublicOrder200JSONResponse(publicOrderDTO(o)), nil
}

func (h *POSHandler) SubscribePosPublicPush(ctx context.Context, req api.SubscribePosPublicPushRequestObject) (api.SubscribePosPublicPushResponseObject, error) {
	b := req.Body
	if err := h.Svc.SubscribePush(ctx, req.Token, posapp.PushSub{Endpoint: b.Endpoint, P256dh: b.Keys.P256dh, Auth: b.Keys.Auth}); err != nil {
		return nil, err
	}
	return api.SubscribePosPublicPush204Response{}, nil
}

func (h *POSHandler) CancelStalePosMobileOrders(ctx context.Context, req api.CancelStalePosMobileOrdersRequestObject) (api.CancelStalePosMobileOrdersResponseObject, error) {
	var d time.Duration
	if req.Body != nil && req.Body.OlderThanMinutes != nil {
		d = time.Duration(*req.Body.OlderThanMinutes) * time.Minute
	}
	n, err := h.Svc.CancelStaleMobile(ctx, h.actor(ctx), req.ShopId, d)
	if err != nil {
		return nil, err
	}
	return api.CancelStalePosMobileOrders200JSONResponse{Cancelled: n}, nil
}

func (h *POSHandler) GetPosMobile(ctx context.Context, _ api.GetPosMobileRequestObject) (api.GetPosMobileResponseObject, error) {
	p, err := h.Svc.MobilePaused(ctx, h.actor(ctx))
	if err != nil {
		return nil, err
	}
	return api.GetPosMobile200JSONResponse{Paused: p}, nil
}

func (h *POSHandler) PutPosMobile(ctx context.Context, req api.PutPosMobileRequestObject) (api.PutPosMobileResponseObject, error) {
	if err := h.Svc.SetMobilePaused(ctx, h.actor(ctx), req.Body.Paused); err != nil {
		return nil, err
	}
	return api.PutPosMobile200JSONResponse{Paused: req.Body.Paused}, nil
}

func (h *POSHandler) StreamPosPublicOrder(ctx context.Context, req api.StreamPosPublicOrderRequestObject) (api.StreamPosPublicOrderResponseObject, error) {
	shop, key, err := h.Svc.MobileOrderShop(ctx, req.Token)
	if err != nil {
		return nil, err
	}
	sub, err := h.Hub.Subscribe(key, shop)
	if err != nil {
		return nil, err
	}
	return posPublicStream{ctx: ctx, hub: h.Hub, sub: sub, svc: h.Svc, token: req.Token}, nil
}

// posPublicDebounce は店舗の注文の通知をまとめる間隔（前に N 組が変わるたびに読み直さない）。
var posPublicDebounce = 300 * time.Millisecond

// posPublicStream は来場者の注文の SSE。店舗の通知の中身は送らず、自分の注文を読み直して変わったときだけ送る。
type posPublicStream struct {
	ctx   context.Context
	hub   *pospg.Hub
	sub   *pospg.Sub
	svc   *posapp.Service
	token string
}

func (s posPublicStream) VisitStreamPosPublicOrderResponse(w http.ResponseWriter) error {
	defer s.hub.Unsubscribe(s.sub)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	var last []byte
	// send は注文を読み直し、変わっていれば送る。受け渡し・取り消しなら done
	send := func() (done bool, err error) {
		o, err := s.svc.MobileOrder(s.ctx, s.token)
		if err != nil {
			return true, err
		}
		b, err := json.Marshal(publicOrderDTO(o))
		if err != nil {
			return true, err
		}
		if !bytes.Equal(b, last) {
			if _, err := fmt.Fprintf(w, "event: order\ndata: %s\n\n", b); err != nil {
				return true, err
			}
			last = b
		}
		return o.Kitchen == posdomain.KitchenServed || o.Kitchen == posdomain.KitchenCancelled, rc.Flush()
	}
	if _, err := fmt.Fprint(w, "retry: 5000\n\n"); err != nil {
		return nil
	}
	if done, err := send(); done || err != nil {
		return nil
	}
	tick := time.NewTicker(posPing)
	defer tick.Stop()
	var due <-chan time.Time
	for {
		select {
		case <-s.ctx.Done():
			return nil
		case <-s.sub.Gone:
			return nil
		case ev := <-s.sub.C:
			if (ev.Kind == "order" || ev.Kind == "resync") && due == nil {
				due = time.After(posPublicDebounce)
			}
		case <-due:
			due = nil
			if done, err := send(); done || err != nil {
				return nil
			}
		case <-tick.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil || rc.Flush() != nil {
				return nil
			}
		}
	}
}
