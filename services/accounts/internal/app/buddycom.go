package app

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/api"
	bcapp "github.com/fumikun/hr/services/accounts/internal/buddycom/app"
	bcdomain "github.com/fumikun/hr/services/accounts/internal/buddycom/domain"
)

// BuddycomHandler は KOS からの同期（利用の許可の全体の置き換え・テナント）と、KOS の人のページのためのログインの記録。
// 呼べるのは KOS のサービスの token だけ（accounts:buddycom.sync・accounts:buddycom.read。internal_auth.go と authz）。
type BuddycomHandler struct {
	Svc *bcapp.Service
}

// ReplaceBuddycomEntitlements は人の利用の許可を、渡した一覧で置き換える（全体の置き換え）。
func (h *BuddycomHandler) ReplaceBuddycomEntitlements(ctx context.Context, req api.ReplaceBuddycomEntitlementsRequestObject) (api.ReplaceBuddycomEntitlementsResponseObject, error) {
	if req.Body == nil {
		return nil, bcdomain.ErrInvalid
	}
	items := make([]bcdomain.Entitlement, 0, len(req.Body.Entitlements))
	for _, e := range req.Body.Entitlements {
		items = append(items, bcEntitlementOf(req.PersonId, e))
	}
	if err := h.Svc.Replace(ctx, req.PersonId, items); err != nil {
		return nil, err
	}
	return api.ReplaceBuddycomEntitlements204Response{}, nil
}

// DeleteBuddycomEntitlements は人の利用の許可を全部消す。
func (h *BuddycomHandler) DeleteBuddycomEntitlements(ctx context.Context, req api.DeleteBuddycomEntitlementsRequestObject) (api.DeleteBuddycomEntitlementsResponseObject, error) {
	if err := h.Svc.Delete(ctx, req.PersonId); err != nil {
		return nil, err
	}
	return api.DeleteBuddycomEntitlements204Response{}, nil
}

// ListBuddycomLogins は人のログインの記録（新しい順）。
func (h *BuddycomHandler) ListBuddycomLogins(ctx context.Context, req api.ListBuddycomLoginsRequestObject) (api.ListBuddycomLoginsResponseObject, error) {
	limit := 50
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
	}
	rows, err := h.Svc.Logins(ctx, req.Params.PersonId, limit)
	if err != nil {
		return nil, err
	}
	out := make(api.ListBuddycomLogins200JSONResponse, 0, len(rows))
	for _, r := range rows {
		b := api.BuddycomLogin{Id: r.ID, At: r.At, PersonId: r.PersonID, Result: api.BuddycomLoginResult(r.Result)}
		if r.EntitlementID != nil {
			id := *r.EntitlementID
			b.EntitlementId = &id
		}
		if r.Reason != "" {
			reason := r.Reason
			b.Reason = &reason
		}
		if r.SessionID != nil {
			sid := *r.SessionID
			b.SessionId = &sid
		}
		out = append(out, b)
	}
	return out, nil
}

// SetBuddycomTenant はテナントのドメインを設定する。
func (h *BuddycomHandler) SetBuddycomTenant(ctx context.Context, req api.SetBuddycomTenantRequestObject) (api.SetBuddycomTenantResponseObject, error) {
	if req.Body == nil {
		return nil, bcdomain.ErrInvalid
	}
	if err := h.Svc.SetTenant(ctx, req.Body.Domain); err != nil {
		return nil, err
	}
	return api.SetBuddycomTenant204Response{}, nil
}

// bcEntitlementOf は KOS から来た1件を、写しの形にする（人の id は経路の値）。
func bcEntitlementOf(person uuid.UUID, e api.BuddycomEntitlement) bcdomain.Entitlement {
	out := bcdomain.Entitlement{ID: e.Id.String(), PersonID: person.String(), LoginID: e.LoginId, Kind: string(e.Kind),
		ValidFrom: e.ValidFrom, ValidUntil: e.ValidUntil, Approved: e.Approved, Revoked: e.Revoked,
		DistributionFrom: e.DistributionFrom, DistributionUntil: e.DistributionUntil}
	if e.DisplayName != nil {
		out.DisplayName = *e.DisplayName
	}
	if e.DepartmentName != nil {
		out.DepartmentName = *e.DepartmentName
	}
	if e.Title != nil {
		out.Title = *e.Title
	}
	return out
}

// buddycomProblem は Buddycom の内部 API のエラーを、問題の応答に対応させる。
func buddycomProblem(err error) (status int, typ, title string, ok bool) {
	switch {
	case errors.Is(err, bcapp.ErrPersonNotFound):
		return 404, "not-found", "not found", true
	case errors.Is(err, bcapp.ErrTenantNotSet):
		return 503, "buddycom-tenant-unset", "the Buddycom tenant domain is not set", true
	case errors.Is(err, bcdomain.ErrInvalid):
		return 400, "invalid-request", "the submitted content is invalid", true
	case errors.Is(err, bcdomain.ErrIDConflict):
		return 409, "conflict", "the entitlement id is already used by another person", true
	}
	return 0, "", "", false
}
