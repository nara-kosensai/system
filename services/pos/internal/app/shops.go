package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/rp/principal"
	"github.com/fumikun/hr/libs/go/rp/sessions"
	"github.com/fumikun/hr/libs/go/rp/web"
	"github.com/fumikun/hr/services/pos/internal/api"
	"github.com/fumikun/hr/services/pos/internal/config"
	pospg "github.com/fumikun/hr/services/pos/internal/pos/adapter/out/pg"
	posapp "github.com/fumikun/hr/services/pos/internal/pos/app"
	posdomain "github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// POSHandler は /api/v1/pos/*（SPEC-21）。
type POSHandler struct {
	Svc *posapp.Service
	Hub *pospg.Hub
	Cfg *config.Config
	// Ident は再認証（step-up）の判定に使う（21-FR-92）
	Ident *sessions.Service
}

// actor は要求の主体。委員会はいまは管理者（SPEC-09 の owner_dept ができたら模擬店部のスタッフも）。
func (h *POSHandler) actor(ctx context.Context) posapp.Actor {
	p := principal.PrincipalFrom(ctx)
	a := posapp.Actor{RequestID: httpx.RequestID(ctx)}
	if p != nil {
		a.Person, a.Session, a.Committee = p.PersonID, p.SessionID, p.IsAdmin
	}
	if _, r := web.HTTPFrom(ctx); r != nil {
		a.IP = web.ClientIP(r, h.Cfg.TrustProxy)
	}
	if p == nil {
		a.Device = posDeviceFrom(ctx)
	}
	return a
}

// errPreconditionFailed は If-Match の版が違う（412）。
var errPreconditionFailed = errors.New("pos: version mismatch")

// parseIfMatch は If-Match（"3"・3・W/"3"）から版を読む。
func parseIfMatch(v string) (int, error) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "W/")
	n, err := strconv.Atoi(strings.Trim(v, `"`))
	if err != nil || n < 1 {
		return 0, posdomain.ErrInvalid
	}
	return n, nil
}

// posProblem は pos のエラーを応答に対応させる。
func posProblem(err error) (status int, typ, title string, ok bool) {
	switch {
	case errors.Is(err, pospg.ErrTooMany):
		return http.StatusTooManyRequests, "rate-limited", "too many simultaneous connections; please close other tabs", true
	case errors.Is(err, posdomain.ErrMobileClosed):
		var mc posdomain.MobileClosedError
		title := "モバイルの注文は受付停止中です"
		if errors.As(err, &mc) && mc.State == posdomain.MobileQueueFull {
			title = "混み合っているため、モバイルの注文を一時停止中です。しばらくして再度お試しください"
		}
		return http.StatusConflict, "pos-mobile-closed", title, true
	case errors.Is(err, posdomain.ErrRateLimited):
		return http.StatusTooManyRequests, "rate-limited", "too many orders; please wait a moment", true
	case errors.Is(err, posdomain.ErrTooManyOpen):
		return http.StatusConflict, "pos-too-many-open", "too many unreceived orders; receive them before ordering again", true
	case errors.Is(err, posdomain.ErrPushOff):
		return http.StatusConflict, "pos-push-off", "push notifications are unavailable", true
	case errors.Is(err, posdomain.ErrNotFound):
		return http.StatusNotFound, "not-found", "not found", true
	case errors.Is(err, posdomain.ErrForbidden):
		return http.StatusForbidden, "forbidden", "you do not have permission for this shop's operation", true
	case errors.Is(err, posdomain.ErrStepUp):
		return http.StatusUnauthorized, "step-up-required", "please verify your identity again", true
	case errors.Is(err, posdomain.ErrDirectoryMember):
		return http.StatusConflict, "pos-directory-member", "this person's role comes from the directory; change it there", true
	case errors.Is(err, posdomain.ErrLocked):
		return http.StatusForbidden, "pos-locked", "items fixed by the committee cannot be changed", true
	case errors.Is(err, posdomain.ErrConflict), errors.Is(err, errPreconditionFailed):
		return http.StatusPreconditionFailed, "precondition-failed", "someone else changed it first; please reload", true
	case errors.Is(err, posdomain.ErrInvalid):
		return http.StatusBadRequest, "invalid-request", "the submitted content is invalid", true
	case errors.Is(err, posdomain.ErrCodeTaken):
		return http.StatusConflict, "pos-code-taken", "this shop code is already in use", true
	case errors.Is(err, posdomain.ErrStockShort):
		return http.StatusConflict, "pos-stock-short", "not enough stock", true
	case errors.Is(err, posdomain.ErrNotCounting):
		return http.StatusConflict, "pos-not-counting", "stock is not tracked for this product", true
	case errors.Is(err, posdomain.ErrInUse):
		return http.StatusConflict, "pos-in-use", "products with orders cannot be deleted; hide them instead", true
	case errors.Is(err, posdomain.ErrTransition):
		return http.StatusConflict, "pos-transition", "not allowed in this order status", true
	case errors.Is(err, posdomain.ErrSoldOut):
		return http.StatusConflict, "pos-sold-out", "some items are sold out", true
	case errors.Is(err, posdomain.ErrShopClosed):
		return http.StatusConflict, "pos-shop-closed", "the shop is not accepting orders", true
	case errors.Is(err, posdomain.ErrReasonNeeded):
		return http.StatusBadRequest, "pos-reason-required", "please enter a reason", true
	case errors.Is(err, posdomain.ErrIDReused):
		return http.StatusConflict, "pos-id-reused", "the order ID is already used by another order", true
	case errors.Is(err, posdomain.ErrNoNotice):
		return http.StatusConflict, "pos-no-notice", "no approved sales notice for this shop's participation", true
	}
	return 0, "", "", false
}

func posShopDTO(s *posapp.Shop) api.PosShop {
	locked := make([]api.PosLock, 0, len(s.Locked))
	for _, l := range s.Locked {
		locked = append(locked, api.PosLock(l))
	}
	role := api.PosShopMyRoleNone
	if s.MyRole.Valid() {
		role = api.PosShopMyRole(s.MyRole)
	}
	return api.PosShop{
		Id: s.ID, ParticipationId: s.ParticipationID, Code: s.Code, Name: s.Name, Place: s.Place,
		Status: api.PosShopStatus(s.Status), MobileEnabled: s.MobileEnabled, MobileQueueLimit: s.MobileQueueLimit,
		Settings: api.PosShopSettings{AutoServeNoKitchen: s.Settings.AutoServeNoKitchen},
		Locked:   locked, Version: s.Version, MyRole: role,
	}
}

func posProductDTO(p *posapp.Product) api.PosProduct {
	return api.PosProduct{Id: p.ID, CategoryId: p.CategoryID, Name: p.Name, Price: p.Price, Sort: p.Sort,
		NeedsKitchen: p.NeedsKitchen, Mobile: p.Mobile, Visible: p.Visible, SoldOut: p.SoldOut, Stock: p.Stock, Version: p.Version,
		Allergens: posAllergensDTO(p.Allergens)}
}

// posAllergensDTO は未登録（nil）なら項目ごと出さず、該当なしは空の配列で出す。
func posAllergensDTO(in []string) *[]api.PosAllergen {
	if in == nil {
		return nil
	}
	out := make([]api.PosAllergen, len(in))
	for i, a := range in {
		out[i] = api.PosAllergen(a)
	}
	return &out
}

func posAllergensInput(in *[]api.PosAllergen) *[]string {
	if in == nil {
		return nil
	}
	out := make([]string, len(*in))
	for i, a := range *in {
		out[i] = string(a)
	}
	return &out
}

func posCategoryDTO(c *posapp.Category) api.PosCategory {
	return api.PosCategory{Id: c.ID, Name: c.Name, Sort: c.Sort}
}

func (h *POSHandler) ListPosShops(ctx context.Context, _ api.ListPosShopsRequestObject) (api.ListPosShopsResponseObject, error) {
	shops, err := h.Svc.ListShops(ctx, h.actor(ctx))
	if err != nil {
		return nil, err
	}
	items := make([]api.PosShop, 0, len(shops))
	for i := range shops {
		items = append(items, posShopDTO(&shops[i]))
	}
	return api.ListPosShops200JSONResponse{Items: items}, nil
}

func (h *POSHandler) CreatePosShop(ctx context.Context, req api.CreatePosShopRequestObject) (api.CreatePosShopResponseObject, error) {
	if req.Body == nil {
		return nil, posdomain.ErrInvalid
	}
	s, err := h.Svc.CreateShop(ctx, h.actor(ctx), posapp.NewShop{Code: req.Body.Code, Name: req.Body.Name,
		Place: req.Body.Place, ParticipationID: req.Body.ParticipationId})
	if err != nil {
		return nil, err
	}
	return api.CreatePosShop201JSONResponse(posShopDTO(s)), nil
}

func (h *POSHandler) GetPosShop(ctx context.Context, req api.GetPosShopRequestObject) (api.GetPosShopResponseObject, error) {
	s, err := h.Svc.GetShop(ctx, h.actor(ctx), req.ShopId)
	if err != nil {
		return nil, err
	}
	return api.GetPosShop200JSONResponse(posShopDTO(s)), nil
}

func (h *POSHandler) UpdatePosShop(ctx context.Context, req api.UpdatePosShopRequestObject) (api.UpdatePosShopResponseObject, error) {
	if req.Body == nil {
		return nil, posdomain.ErrInvalid
	}
	v, err := parseIfMatch(req.Params.IfMatch)
	if err != nil {
		return nil, err
	}
	b := req.Body
	p := posapp.ShopPatch{Code: b.Code, Name: b.Name, Place: b.Place, MobileEnabled: b.MobileEnabled, MobileQueueLimit: b.MobileQueueLimit}
	if b.Status != nil {
		st := posdomain.ShopStatus(*b.Status)
		p.Status = &st
	}
	if b.Settings != nil {
		p.Settings = &posapp.Settings{AutoServeNoKitchen: b.Settings.AutoServeNoKitchen}
	}
	if b.Locked != nil {
		ls := posdomain.Locks{}
		for _, l := range *b.Locked {
			ls = append(ls, posdomain.Lock(l))
		}
		p.Locked = &ls
	}
	a := h.actor(ctx)
	if b.Locked != nil {
		a.StepUp = h.stepUpOK(ctx) // 設定の固定は再認証が要る（21-FR-92）
	}
	s, err := h.Svc.UpdateShop(ctx, a, req.ShopId, v, p)
	if err != nil {
		return nil, err
	}
	return api.UpdatePosShop200JSONResponse(posShopDTO(s)), nil
}

func (h *POSHandler) ListPosMembers(ctx context.Context, req api.ListPosMembersRequestObject) (api.ListPosMembersResponseObject, error) {
	ms, err := h.Svc.ListMembers(ctx, h.actor(ctx), req.ShopId)
	if err != nil {
		return nil, err
	}
	items := make([]api.PosMember, 0, len(ms))
	for _, m := range ms {
		items = append(items, api.PosMember{PersonId: m.PersonID, Name: m.Name, Email: m.Email,
			Role: api.PosRole(m.Role), Source: api.PosMemberSource(m.Source)})
	}
	return api.ListPosMembers200JSONResponse{Items: items}, nil
}

func (h *POSHandler) PutPosMember(ctx context.Context, req api.PutPosMemberRequestObject) (api.PutPosMemberResponseObject, error) {
	if req.Body == nil {
		return nil, posdomain.ErrInvalid
	}
	if err := h.Svc.PutMember(ctx, h.actor(ctx), req.ShopId, req.PersonId, posdomain.Role(req.Body.Role)); err != nil {
		return nil, err
	}
	return api.PutPosMember204Response{}, nil
}

func (h *POSHandler) DeletePosMember(ctx context.Context, req api.DeletePosMemberRequestObject) (api.DeletePosMemberResponseObject, error) {
	if err := h.Svc.DeleteMember(ctx, h.actor(ctx), req.ShopId, req.PersonId); err != nil {
		return nil, err
	}
	return api.DeletePosMember204Response{}, nil
}

func (h *POSHandler) GetPosCatalog(ctx context.Context, req api.GetPosCatalogRequestObject) (api.GetPosCatalogResponseObject, error) {
	c, err := h.Svc.GetCatalog(ctx, h.actor(ctx), req.ShopId)
	if err != nil {
		return nil, err
	}
	out := api.GetPosCatalog200JSONResponse{Categories: make([]api.PosCategory, 0, len(c.Categories)),
		Products: make([]api.PosProduct, 0, len(c.Products))}
	for i := range c.Categories {
		out.Categories = append(out.Categories, posCategoryDTO(&c.Categories[i]))
	}
	for i := range c.Products {
		out.Products = append(out.Products, posProductDTO(&c.Products[i]))
	}
	return out, nil
}

func (h *POSHandler) CreatePosCategory(ctx context.Context, req api.CreatePosCategoryRequestObject) (api.CreatePosCategoryResponseObject, error) {
	if req.Body == nil {
		return nil, posdomain.ErrInvalid
	}
	sort := 0
	if req.Body.Sort != nil {
		sort = *req.Body.Sort
	}
	c, err := h.Svc.CreateCategory(ctx, h.actor(ctx), req.ShopId, req.Body.Name, sort)
	if err != nil {
		return nil, err
	}
	return api.CreatePosCategory201JSONResponse(posCategoryDTO(c)), nil
}

func (h *POSHandler) UpdatePosCategory(ctx context.Context, req api.UpdatePosCategoryRequestObject) (api.UpdatePosCategoryResponseObject, error) {
	if req.Body == nil {
		return nil, posdomain.ErrInvalid
	}
	c, err := h.Svc.UpdateCategory(ctx, h.actor(ctx), req.ShopId, req.CategoryId, req.Body.Name, req.Body.Sort)
	if err != nil {
		return nil, err
	}
	return api.UpdatePosCategory200JSONResponse(posCategoryDTO(c)), nil
}

func (h *POSHandler) DeletePosCategory(ctx context.Context, req api.DeletePosCategoryRequestObject) (api.DeletePosCategoryResponseObject, error) {
	if err := h.Svc.DeleteCategory(ctx, h.actor(ctx), req.ShopId, req.CategoryId); err != nil {
		return nil, err
	}
	return api.DeletePosCategory204Response{}, nil
}

func (h *POSHandler) CreatePosProduct(ctx context.Context, req api.CreatePosProductRequestObject) (api.CreatePosProductResponseObject, error) {
	if req.Body == nil {
		return nil, posdomain.ErrInvalid
	}
	b := req.Body
	p, err := h.Svc.CreateProduct(ctx, h.actor(ctx), req.ShopId, posapp.ProductInput{CategoryID: b.CategoryId,
		Name: &b.Name, Price: &b.Price, Sort: b.Sort, NeedsKitchen: b.NeedsKitchen, Mobile: b.Mobile, Visible: b.Visible, Stock: b.Stock,
		Allergens: posAllergensInput(b.Allergens)})
	if err != nil {
		return nil, err
	}
	return api.CreatePosProduct201JSONResponse(posProductDTO(p)), nil
}

func (h *POSHandler) UpdatePosProduct(ctx context.Context, req api.UpdatePosProductRequestObject) (api.UpdatePosProductResponseObject, error) {
	if req.Body == nil {
		return nil, posdomain.ErrInvalid
	}
	v, err := parseIfMatch(req.Params.IfMatch)
	if err != nil {
		return nil, err
	}
	b := req.Body
	in := posapp.ProductInput{CategoryID: b.CategoryId, Name: b.Name, Price: b.Price, Sort: b.Sort,
		NeedsKitchen: b.NeedsKitchen, Mobile: b.Mobile, Visible: b.Visible, Counting: b.Counting,
		Allergens: posAllergensInput(b.Allergens)}
	in.ClearAllergens = b.ClearAllergens != nil && *b.ClearAllergens
	in.ClearCategory = b.ClearCategory != nil && *b.ClearCategory
	p, err := h.Svc.UpdateProduct(ctx, h.actor(ctx), req.ShopId, req.ProductId, v, in)
	if err != nil {
		return nil, err
	}
	return api.UpdatePosProduct200JSONResponse(posProductDTO(p)), nil
}

func (h *POSHandler) SortPosProducts(ctx context.Context, req api.SortPosProductsRequestObject) (api.SortPosProductsResponseObject, error) {
	if req.Body == nil {
		return nil, posdomain.ErrInvalid
	}
	if err := h.Svc.SortProducts(ctx, h.actor(ctx), req.ShopId, req.Body.ProductIds); err != nil {
		return nil, err
	}
	return api.SortPosProducts204Response{}, nil
}

func (h *POSHandler) DeletePosProduct(ctx context.Context, req api.DeletePosProductRequestObject) (api.DeletePosProductResponseObject, error) {
	if err := h.Svc.DeleteProduct(ctx, h.actor(ctx), req.ShopId, req.ProductId); err != nil {
		return nil, err
	}
	return api.DeletePosProduct204Response{}, nil
}

func (h *POSHandler) SetPosSoldOut(ctx context.Context, req api.SetPosSoldOutRequestObject) (api.SetPosSoldOutResponseObject, error) {
	if req.Body == nil {
		return nil, posdomain.ErrInvalid
	}
	p, err := h.Svc.SetSoldOut(ctx, h.actor(ctx), req.ShopId, req.ProductId, req.Body.SoldOut)
	if err != nil {
		return nil, err
	}
	return api.SetPosSoldOut200JSONResponse(posProductDTO(p)), nil
}

func (h *POSHandler) ListPosStockLogs(ctx context.Context, req api.ListPosStockLogsRequestObject) (api.ListPosStockLogsResponseObject, error) {
	logs, err := h.Svc.ListStockLogs(ctx, h.actor(ctx), req.ShopId, req.ProductId)
	if err != nil {
		return nil, err
	}
	items := make([]api.PosStockLog, 0, len(logs))
	for _, l := range logs {
		items = append(items, api.PosStockLog{Id: l.ID, Delta: l.Delta, Stock: l.Stock, Reason: api.PosStockLogReason(l.Reason),
			OrderId: l.OrderID, Actor: l.Actor, At: l.At})
	}
	return api.ListPosStockLogs200JSONResponse{Items: items}, nil
}

func (h *POSHandler) AdjustPosStock(ctx context.Context, req api.AdjustPosStockRequestObject) (api.AdjustPosStockResponseObject, error) {
	if req.Body == nil {
		return nil, posdomain.ErrInvalid
	}
	p, err := h.Svc.AdjustStock(ctx, h.actor(ctx), req.ShopId, req.ProductId, req.Body.Delta, posdomain.StockReason(req.Body.Reason))
	if err != nil {
		return nil, err
	}
	return api.AdjustPosStock200JSONResponse(posProductDTO(p)), nil
}

// ---- 注文・会計・キッチン（SPEC-21 段2）----

func posOrderDTO(o *posapp.Order) api.PosOrder {
	out := api.PosOrder{Id: o.ID, BusinessDay: openapi_types.Date{Time: o.BusinessDay}, Number: o.Number,
		Source: api.PosOrderSource(o.Source), KitchenStatus: api.PosOrderKitchenStatus(o.Kitchen),
		Total: o.Total, Items: make([]api.PosOrderItem, 0, len(o.Items)),
		CreatedAt: o.CreatedAt, ReadyAt: o.ReadyAt, ServedAt: o.ServedAt, CancelledAt: o.CancelledAt}
	for _, it := range o.Items {
		out.Items = append(out.Items, api.PosOrderItem{Id: it.ID, Line: it.Line, ProductId: it.ProductID, Name: it.Name,
			UnitPrice: it.UnitPrice, Qty: it.Qty, NeedsKitchen: it.NeedsKitchen, DoneAt: it.DoneAt})
	}
	return out
}

func posOrderResp(o *posapp.Order) api.PosOrderJSONResponse {
	return api.PosOrderJSONResponse(posOrderDTO(o))
}

func (h *POSHandler) ListPosOrders(ctx context.Context, req api.ListPosOrdersRequestObject) (api.ListPosOrdersResponseObject, error) {
	f := posapp.OrderFilter{View: posapp.OrderView(req.Params.View)}
	if req.Params.Status != nil {
		f.Status = posdomain.KitchenStatus(*req.Params.Status)
	}
	if req.Params.Day != nil {
		f.Day = req.Params.Day.Time
	}
	if req.Params.Before != nil {
		f.Before = *req.Params.Before
	}
	if req.Params.Limit != nil {
		f.Limit = *req.Params.Limit
	}
	list, err := h.Svc.ListOrders(ctx, h.actor(ctx), req.ShopId, f)
	if err != nil {
		return nil, err
	}
	out := api.ListPosOrders200JSONResponse{Items: make([]api.PosOrder, 0, len(list))}
	for i := range list {
		out.Items = append(out.Items, posOrderDTO(&list[i]))
	}
	if f.View == posapp.ViewHistory && len(list) > 0 && list[len(list)-1].Seq > 1 {
		limit := f.Limit
		if limit < 1 || limit > 100 {
			limit = 50
		}
		if len(list) == limit {
			next := list[len(list)-1].Seq
			out.NextBefore = &next
		}
	}
	return out, nil
}

func (h *POSHandler) CreatePosOrder(ctx context.Context, req api.CreatePosOrderRequestObject) (api.CreatePosOrderResponseObject, error) {
	if req.Body == nil {
		return nil, posdomain.ErrInvalid
	}
	in := posapp.NewOrder{ID: req.Body.Id}
	for _, l := range req.Body.Lines {
		in.Lines = append(in.Lines, posapp.LineInput{ProductID: l.ProductId, Qty: l.Qty})
	}
	o, created, err := h.Svc.CreateOrder(ctx, h.actor(ctx), req.ShopId, in)
	if err != nil {
		return nil, err
	}
	if !created {
		return api.CreatePosOrder200JSONResponse(posOrderDTO(o)), nil
	}
	return api.CreatePosOrder201JSONResponse(posOrderDTO(o)), nil
}

func (h *POSHandler) GetPosOrder(ctx context.Context, req api.GetPosOrderRequestObject) (api.GetPosOrderResponseObject, error) {
	o, evs, err := h.Svc.GetOrder(ctx, h.actor(ctx), req.ShopId, req.OrderId)
	if err != nil {
		return nil, err
	}
	out := api.GetPosOrder200JSONResponse{Order: posOrderDTO(o), Events: make([]api.PosOrderEvent, 0, len(evs))}
	for _, e := range evs {
		ev := api.PosOrderEvent{Kind: e.Kind, Actor: e.Actor, At: e.At}
		if len(e.Detail) > 0 {
			d := e.Detail
			ev.Detail = &d
		}
		out.Events = append(out.Events, ev)
	}
	return out, nil
}

func (h *POSHandler) AdvancePosOrder(ctx context.Context, req api.AdvancePosOrderRequestObject) (api.AdvancePosOrderResponseObject, error) {
	if req.Body == nil {
		return nil, posdomain.ErrInvalid
	}
	to := posdomain.KitchenStatus(req.Body.To)
	if req.Body.To == "back" {
		to = ""
	}
	o, err := h.Svc.Advance(ctx, h.actor(ctx), req.ShopId, req.OrderId, to)
	if err != nil {
		return nil, err
	}
	return api.AdvancePosOrder200JSONResponse{PosOrderJSONResponse: posOrderResp(o)}, nil
}

func (h *POSHandler) MarkPosOrderItem(ctx context.Context, req api.MarkPosOrderItemRequestObject) (api.MarkPosOrderItemResponseObject, error) {
	if req.Body == nil {
		return nil, posdomain.ErrInvalid
	}
	o, err := h.Svc.MarkItem(ctx, h.actor(ctx), req.ShopId, req.OrderId, req.ItemId, req.Body.Done)
	if err != nil {
		return nil, err
	}
	return api.MarkPosOrderItem200JSONResponse{PosOrderJSONResponse: posOrderResp(o)}, nil
}

func (h *POSHandler) CancelPosOrder(ctx context.Context, req api.CancelPosOrderRequestObject) (api.CancelPosOrderResponseObject, error) {
	reason := ""
	if req.Body != nil && req.Body.Reason != nil {
		reason = *req.Body.Reason
	}
	a := h.actor(ctx)
	a.StepUp = h.stepUpOK(ctx) // 受け渡し済みの取り消しは再認証が要る（21-FR-92）。ほかの取り消しは見ない
	o, err := h.Svc.CancelOrder(ctx, a, req.ShopId, req.OrderId, reason)
	if err != nil {
		return nil, err
	}
	return api.CancelPosOrder200JSONResponse{PosOrderJSONResponse: posOrderResp(o)}, nil
}

// ---- リアルタイム（SSE。SPEC-21 段3）----

// posStream は SSE の応答。生成した strict ハンドラの Visit で書き続ける。
type posStream struct {
	ctx       context.Context
	hub       *pospg.Hub
	sub       *pospg.Sub
	replay    []posapp.Event
	truncated bool
	all       bool // 全店舗（委員会）。data に shop を入れる
}

func (s posStream) VisitStreamPosShopEventsResponse(w http.ResponseWriter) error { return s.serve(w) }
func (s posStream) VisitStreamPosEventsResponse(w http.ResponseWriter) error     { return s.serve(w) }

// posPing は接続を保つための空行の間隔（プロキシの無通信の切断より短く）。
var posPing = 25 * time.Second

func (s posStream) serve(w http.ResponseWriter) error {
	defer s.hub.Unsubscribe(s.sub)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	var last int64
	write := func(ev posapp.Event) error {
		data := ev.Data
		if s.all && ev.ShopID != uuid.Nil {
			data = map[string]any{"shop": ev.ShopID.String()}
			for k, v := range ev.Data {
				data[k] = v
			}
		}
		b, err := json.Marshal(data)
		if err != nil {
			return err
		}
		if ev.ID > 0 {
			if _, err := fmt.Fprintf(w, "id: %d\n", ev.ID); err != nil {
				return err
			}
			last = ev.ID
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Kind, b); err != nil {
			return err
		}
		return nil
	}
	if _, err := fmt.Fprint(w, "retry: 3000\n\n"); err != nil {
		return nil
	}
	_ = write(posapp.Event{Kind: "ready"})
	for _, ev := range s.replay {
		if err := write(ev); err != nil {
			return nil
		}
	}
	if s.truncated {
		_ = write(posapp.Event{Kind: "resync"})
	}
	if err := rc.Flush(); err != nil {
		return nil
	}
	tick := time.NewTicker(posPing)
	defer tick.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return nil
		case <-s.sub.Gone:
			return nil
		case ev := <-s.sub.C:
			if ev.ID > 0 && ev.ID <= last {
				continue // 取りこぼしの埋め合わせで送った分
			}
			if write(ev) != nil {
				return nil
			}
		case <-tick.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return nil
			}
		}
		if rc.Flush() != nil {
			return nil
		}
	}
}

func (h *POSHandler) StreamPosShopEvents(ctx context.Context, req api.StreamPosShopEventsRequestObject) (api.StreamPosShopEventsResponseObject, error) {
	a := h.actor(ctx)
	if err := h.Svc.OpenStream(ctx, a, req.ShopId); err != nil {
		return nil, err
	}
	key := a.Person
	if a.Device != nil {
		key = a.Device.ID
	}
	sub, err := h.Hub.Subscribe(key, req.ShopId)
	if err != nil {
		return nil, err
	}
	st := posStream{ctx: ctx, hub: h.Hub, sub: sub}
	if req.Params.LastEventID != nil {
		if after, perr := strconv.ParseInt(strings.TrimSpace(*req.Params.LastEventID), 10, 64); perr == nil && after > 0 {
			st.replay, st.truncated, err = h.Svc.Replay(ctx, req.ShopId, after)
			if err != nil {
				h.Hub.Unsubscribe(sub)
				return nil, err
			}
		}
	}
	return st, nil
}

func (h *POSHandler) StreamPosEvents(ctx context.Context, _ api.StreamPosEventsRequestObject) (api.StreamPosEventsResponseObject, error) {
	a := h.actor(ctx)
	sub, err := h.Hub.Subscribe(a.Person, uuid.Nil)
	if err != nil {
		return nil, err
	}
	return posStream{ctx: ctx, hub: h.Hub, sub: sub, all: true}, nil
}

// ---- 日ごとの集計（SPEC-21 §3-7）----

func dayOf(d *openapi_types.Date) time.Time {
	if d == nil {
		return time.Time{}
	}
	return d.Time
}

func (h *POSHandler) GetPosSales(ctx context.Context, req api.GetPosSalesRequestObject) (api.GetPosSalesResponseObject, error) {
	ds, err := h.Svc.Sales(ctx, h.actor(ctx), req.ShopId, dayOf(req.Params.Day))
	if err != nil {
		return nil, err
	}
	out := api.GetPosSales200JSONResponse{Day: openapi_types.Date{Time: ds.Day}, Total: ds.Total, Orders: ds.Orders,
		Products: make([]api.PosProductSales, 0, len(ds.Products))}
	for _, p := range ds.Products {
		out.Products = append(out.Products, api.PosProductSales{Name: p.Name, ProductId: p.ProductID, Qty: p.Qty, Sales: p.Sales})
	}
	return out, nil
}

func (h *POSHandler) GetPosOverview(ctx context.Context, req api.GetPosOverviewRequestObject) (api.GetPosOverviewResponseObject, error) {
	day := dayOf(req.Params.Day)
	list, err := h.Svc.Overview(ctx, h.actor(ctx), day)
	if err != nil {
		return nil, err
	}
	if day.IsZero() {
		day = posdomain.BusinessDay(time.Now())
	}
	out := api.GetPosOverview200JSONResponse{Day: openapi_types.Date{Time: day}, Items: make([]api.PosShopSummary, 0, len(list))}
	for i := range list {
		s := &list[i]
		out.Total += s.Total
		out.Orders += s.Orders
		out.Items = append(out.Items, api.PosShopSummary{Shop: posShopDTO(&s.Shop), Queue: s.Queue, SoldOutCount: s.SoldOutCount,
			Total: s.Total, Orders: s.Orders})
	}
	return out, nil
}

// ---- 販売の集計の出力（SPEC-21 21-FR-62・73）と販売届の取り込み（21-FR-76）----

// posCSV は POS の CSV を添付として返す（directory の csvDownload と同じ応答）。
type posCSV struct {
	name string
	body []byte
}

func (d posCSV) write(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", httpx.ContentDisposition("attachment", d.name))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(d.body)))
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(d.body)
	return err
}

func (d posCSV) VisitGetPosSalesCsvResponse(w http.ResponseWriter) error    { return d.write(w) }
func (d posCSV) VisitGetPosAllSalesCsvResponse(w http.ResponseWriter) error { return d.write(w) }

// posRange は from・to（営業日。省略は端を決めない）を読む。
func posRange(from, to *openapi_types.Date) posapp.DayRange {
	return posapp.DayRange{From: dayOf(from), To: dayOf(to)}
}

func (h *POSHandler) GetPosSalesCsv(ctx context.Context, req api.GetPosSalesCsvRequestObject) (api.GetPosSalesCsvResponseObject, error) {
	rep, err := h.Svc.SalesReport(ctx, h.actor(ctx), req.ShopId, posRange(req.Params.From, req.Params.To))
	if err != nil {
		return nil, err
	}
	body, err := posapp.SalesCSV(rep)
	if err != nil {
		return nil, err
	}
	return posCSV{name: "sales.csv", body: body}, nil
}

func (h *POSHandler) GetPosSalesRange(ctx context.Context, req api.GetPosSalesRangeRequestObject) (api.GetPosSalesRangeResponseObject, error) {
	days, err := h.Svc.AllSales(ctx, h.actor(ctx), posRange(req.Params.From, req.Params.To))
	if err != nil {
		return nil, err
	}
	out := api.GetPosSalesRange200JSONResponse{}
	for _, d := range days {
		item := api.PosDaySales{Date: openapi_types.Date{Time: d.Day}, Shops: []api.PosShopDaySales{},
			TotalOrders: d.TotalOrders, TotalSales: d.TotalSales}
		for _, s := range d.Shops {
			item.Shops = append(item.Shops, api.PosShopDaySales{ShopId: s.ShopID, Name: s.Name, Orders: s.Orders, Sales: s.Sales})
		}
		out = append(out, item)
	}
	return out, nil
}

func (h *POSHandler) GetPosAllSalesCsv(ctx context.Context, req api.GetPosAllSalesCsvRequestObject) (api.GetPosAllSalesCsvResponseObject, error) {
	days, err := h.Svc.AllSales(ctx, h.actor(ctx), posRange(req.Params.From, req.Params.To))
	if err != nil {
		return nil, err
	}
	body, err := posapp.AllSalesCSV(days)
	if err != nil {
		return nil, err
	}
	return posCSV{name: "sales-all.csv", body: body}, nil
}

// ListPosShopParticipations は店舗を結びつける模擬店の参加の候補を返す（委員会。21-FR-75）。
func (h *POSHandler) ListPosShopParticipations(ctx context.Context, _ api.ListPosShopParticipationsRequestObject) (api.ListPosShopParticipationsResponseObject, error) {
	items, err := h.Svc.ListShopParticipations(ctx, h.actor(ctx))
	if err != nil {
		return nil, err
	}
	out := api.ListPosShopParticipations200JSONResponse{Items: make([]api.PosShopParticipation, 0, len(items))}
	for _, it := range items {
		id, err := uuid.Parse(it.ID)
		if err != nil {
			continue
		}
		out.Items = append(out.Items, api.PosShopParticipation{Id: id, Name: it.Name,
			OrganizationName: it.OrganizationName, FiscalYearName: it.FiscalYearName, Status: it.Status})
	}
	return out, nil
}

// ListPosSalesNotices は承認済みの販売届の一覧と、その中の品目の配列を返す（取り込みの画面で選ぶ。21-FR-76）。
func (h *POSHandler) ListPosSalesNotices(ctx context.Context, req api.ListPosSalesNoticesRequestObject) (api.ListPosSalesNoticesResponseObject, error) {
	forms, err := h.Svc.SalesNoticeForms(ctx, h.actor(ctx), req.ShopId)
	if err != nil {
		return nil, err
	}
	out := api.ListPosSalesNotices200JSONResponse{Items: make([]api.PosSalesNotice, 0, len(forms))}
	for _, f := range forms {
		lists := posapp.NoticeLists(f.Schema)
		if len(lists) == 0 {
			continue // 品目の配列がない販売届は、取り込めないので出さない
		}
		item := api.PosSalesNotice{RequirementId: f.RequirementID, Name: f.Name, Lists: make([]api.PosSalesNoticeList, 0, len(lists))}
		for _, l := range lists {
			pl := api.PosSalesNoticeList{Path: l.Path, Label: l.Label, Keys: make([]api.PosSalesNoticeKey, 0, len(l.Keys))}
			for _, k := range l.Keys {
				pl.Keys = append(pl.Keys, api.PosSalesNoticeKey{Key: k.Key, Label: k.Label, Kind: api.PosSalesNoticeKeyKind(k.Kind)})
			}
			item.Lists = append(item.Lists, pl)
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

func (h *POSHandler) ImportPosProductsFromSalesNotice(ctx context.Context, req api.ImportPosProductsFromSalesNoticeRequestObject) (api.ImportPosProductsFromSalesNoticeResponseObject, error) {
	if req.Body == nil {
		return nil, posdomain.ErrInvalid
	}
	b := req.Body
	res, err := h.Svc.ImportSalesNotice(ctx, h.actor(ctx), req.ShopId, posapp.NoticeImport{RequirementID: b.RequirementId,
		Field: b.Field, NameKey: b.NameKey, PriceKey: b.PriceKey})
	if err != nil {
		return nil, err
	}
	out := api.ImportPosProductsFromSalesNotice200JSONResponse{Created: make([]api.PosProduct, 0, len(res.Created)),
		Skipped: make([]struct {
			Name   string `json:"name"`
			Reason string `json:"reason"`
		}, 0, len(res.Skipped))}
	for i := range res.Created {
		out.Created = append(out.Created, posProductDTO(&res.Created[i]))
	}
	for _, k := range res.Skipped {
		out.Skipped = append(out.Skipped, struct {
			Name   string `json:"name"`
			Reason string `json:"reason"`
		}{Name: k.Name, Reason: k.Reason})
	}
	return out, nil
}

// signageRow は応答の売れた数の1件（生成された型の無名の構造体と同じ形）。
type signageRow = struct {
	Name      string             `json:"name"`
	ProductId openapi_types.UUID `json:"productId"`
	Qty       int                `json:"qty"`
}

// GetPosDeviceSignage はサイネージの端末の今日の売れた数（21-FR-63）。公開の経路で、端末の Cookie から読む。
func (h *POSHandler) GetPosDeviceSignage(ctx context.Context, _ api.GetPosDeviceSignageRequestObject) (api.GetPosDeviceSignageResponseObject, error) {
	d, err := h.currentDevice(ctx)
	if err != nil {
		return nil, err
	}
	sg, err := h.Svc.Signage(ctx, d)
	if err != nil {
		return nil, err
	}
	out := api.GetPosDeviceSignage200JSONResponse{Day: openapi_types.Date{Time: sg.Day}, Items: make([]signageRow, 0, len(sg.Items))}
	for _, it := range sg.Items {
		out.Items = append(out.Items, signageRow{Name: it.Name, ProductId: it.ProductID, Qty: it.Qty})
	}
	return out, nil
}
