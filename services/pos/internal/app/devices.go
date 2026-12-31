package app

import (
	"context"
	"errors"
	"net/http"

	"github.com/fumikun/hr/libs/go/rp/web"
	"github.com/fumikun/hr/services/pos/internal/api"
	posapp "github.com/fumikun/hr/services/pos/internal/pos/app"
	posdomain "github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// ---- 共用端末（SPEC-21 21-FR-03。段5）----

// DeviceAuth は要求の共用端末の Cookie を確かめる。端末でなければ nil。
type DeviceAuth interface {
	Device(ctx context.Context, r *http.Request) (*posapp.DeviceRef, error)
}

// posDeviceCookie は端末の Cookie の名前（https では __Host-）。POS の口（pos.nara-kosensai.com）の Cookie（21-FR-03）。
func posDeviceCookie(secure bool) string {
	if secure {
		return "__Host-pos_device"
	}
	return "pos_device"
}

type posDeviceAuth struct {
	svc    *posapp.Service
	secure bool
}

func (a posDeviceAuth) Device(ctx context.Context, r *http.Request) (*posapp.DeviceRef, error) {
	ck, err := r.Cookie(posDeviceCookie(a.secure))
	if err != nil || ck.Value == "" {
		return nil, nil
	}
	d, err := a.svc.DeviceByToken(ctx, ck.Value)
	if errors.Is(err, posdomain.ErrNotFound) {
		return nil, nil // 取り消し・期限切れ。ログインしていない要求として扱う
	}
	return d, err
}

type posDeviceKey struct{}

func withPOSDevice(ctx context.Context, d *posapp.DeviceRef) context.Context {
	return context.WithValue(ctx, posDeviceKey{}, d)
}

func posDeviceFrom(ctx context.Context) *posapp.DeviceRef {
	d, _ := ctx.Value(posDeviceKey{}).(*posapp.DeviceRef)
	return d
}

func (h *POSHandler) setDeviceCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{ // #nosec G124 -- Secure は AUTH_URL が https のときだけ真。HttpOnly と SameSite=Strict は常に付ける
		Name: posDeviceCookie(h.Cfg.SecureCookies()), Value: token, Path: "/", HttpOnly: true,
		Secure: h.Cfg.SecureCookies(), SameSite: http.SameSiteStrictMode, MaxAge: maxAge})
}

func posDeviceDTO(d *posapp.Device) api.PosDevice {
	return api.PosDevice{Id: d.ID, Purpose: api.PosDevicePurpose(d.Purpose), Name: d.Name, CreatedAt: d.CreatedAt,
		LastSeenAt: d.LastSeenAt, ExpiresAt: d.ExpiresAt, RevokedAt: d.RevokedAt}
}

func (h *POSHandler) CreatePosDevicePairing(ctx context.Context, req api.CreatePosDevicePairingRequestObject) (api.CreatePosDevicePairingResponseObject, error) {
	code, exp, err := h.Svc.CreatePairing(ctx, h.actor(ctx), req.ShopId, posdomain.Purpose(req.Body.Purpose), req.Body.Name)
	if err != nil {
		return nil, err
	}
	return api.CreatePosDevicePairing201JSONResponse{Code: code, ExpiresAt: exp}, nil
}

func (h *POSHandler) ListPosDevices(ctx context.Context, req api.ListPosDevicesRequestObject) (api.ListPosDevicesResponseObject, error) {
	list, err := h.Svc.ListDevices(ctx, h.actor(ctx), req.ShopId)
	if err != nil {
		return nil, err
	}
	items := make([]api.PosDevice, 0, len(list))
	for i := range list {
		items = append(items, posDeviceDTO(&list[i]))
	}
	return api.ListPosDevices200JSONResponse{Items: items}, nil
}

func (h *POSHandler) RevokePosDevice(ctx context.Context, req api.RevokePosDeviceRequestObject) (api.RevokePosDeviceResponseObject, error) {
	if err := h.Svc.RevokeDevice(ctx, h.actor(ctx), req.ShopId, req.DeviceId); err != nil {
		return nil, err
	}
	return api.RevokePosDevice204Response{}, nil
}

func (h *POSHandler) selfDTO(ctx context.Context, d *posapp.DeviceRef) (api.PosDeviceSelf, error) {
	sh, err := h.Svc.Store.Shop(ctx, d.ShopID)
	if err != nil {
		return api.PosDeviceSelf{}, err
	}
	out := api.PosDeviceSelf{Id: d.ID, Purpose: api.PosDeviceSelfPurpose(d.Purpose), Name: d.Name}
	out.Shop.Id, out.Shop.Code, out.Shop.Name = sh.ID, sh.Code, sh.Name
	return out, nil
}

func (h *POSHandler) PairPosDevice(ctx context.Context, req api.PairPosDeviceRequestObject) (api.PairPosDeviceResponseObject, error) {
	token, d, err := h.Svc.Pair(ctx, h.actor(ctx).IP, req.Body.Code)
	if err != nil {
		return nil, err
	}
	if w, _ := web.HTTPFrom(ctx); w != nil {
		h.setDeviceCookie(w, token, int(posdomain.DeviceMaxAge.Seconds()))
	}
	out, err := h.selfDTO(ctx, &posapp.DeviceRef{ID: d.ID, ShopID: d.ShopID, Purpose: d.Purpose, Name: d.Name})
	if err != nil {
		return nil, err
	}
	return api.PairPosDevice201JSONResponse(out), nil
}

// currentDevice は公開の経路（/pos/device）で Cookie の端末を読む。
func (h *POSHandler) currentDevice(ctx context.Context) (*posapp.DeviceRef, error) {
	_, r := web.HTTPFrom(ctx)
	if r == nil {
		return nil, posdomain.ErrNotFound
	}
	d, err := posDeviceAuth{svc: h.Svc, secure: h.Cfg.SecureCookies()}.Device(ctx, r)
	if err != nil {
		return nil, err
	}
	if d == nil {
		return nil, posdomain.ErrNotFound
	}
	return d, nil
}

func (h *POSHandler) GetPosDeviceSelf(ctx context.Context, _ api.GetPosDeviceSelfRequestObject) (api.GetPosDeviceSelfResponseObject, error) {
	d, err := h.currentDevice(ctx)
	if err != nil {
		return nil, err
	}
	out, err := h.selfDTO(ctx, d)
	if err != nil {
		return nil, err
	}
	return api.GetPosDeviceSelf200JSONResponse(out), nil
}

func (h *POSHandler) UnpairPosDevice(ctx context.Context, _ api.UnpairPosDeviceRequestObject) (api.UnpairPosDeviceResponseObject, error) {
	d, err := h.currentDevice(ctx)
	if err != nil && !errors.Is(err, posdomain.ErrNotFound) {
		return nil, err
	}
	if d != nil {
		if err := h.Svc.Unpair(ctx, d); err != nil {
			return nil, err
		}
	}
	if w, _ := web.HTTPFrom(ctx); w != nil {
		h.setDeviceCookie(w, "", -1)
	}
	return api.UnpairPosDevice204Response{}, nil
}

func (h *POSHandler) GetPosBoard(ctx context.Context, req api.GetPosBoardRequestObject) (api.GetPosBoardResponseObject, error) {
	b, err := h.Svc.GetBoard(ctx, h.actor(ctx), req.ShopId)
	if err != nil {
		return nil, err
	}
	return api.GetPosBoard200JSONResponse{ShopName: b.ShopName, Preparing: b.Preparing, Ready: b.Ready}, nil
}
