package app

import (
	"context"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/fumikun/hr/services/system/internal/api"
	idapp "github.com/fumikun/hr/services/system/internal/identity/app"
	"github.com/fumikun/hr/services/system/internal/identity/domain"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

// RequestPersonMerge は人を統合する（管理者一人で行える。10-FR-13）。操作の名前は、前の申請の形のまま。
func (h *IdentityHandler) RequestPersonMerge(ctx context.Context, req api.RequestPersonMergeRequestObject) (api.RequestPersonMergeResponseObject, error) {
	m, _, _ := h.meta(ctx)
	d, err := h.Svc.MergePerson(ctx, port.PrincipalFrom(ctx), uuid.UUID(req.Body.Keep), uuid.UUID(req.Body.Drop), m)
	if err != nil {
		return nil, err
	}
	return api.RequestPersonMerge201JSONResponse(toDual(*d)), nil
}

// ListDualControl は決まっていない二者承認の申請を返す（管理者）。
func (h *IdentityHandler) ListDualControl(ctx context.Context, _ api.ListDualControlRequestObject) (api.ListDualControlResponseObject, error) {
	list, err := h.Svc.ListPendingDual(ctx, port.PrincipalFrom(ctx))
	if err != nil {
		return nil, err
	}
	out := make(api.ListDualControl200JSONResponse, 0, len(list))
	for _, d := range list {
		out = append(out, toDual(d))
	}
	return out, nil
}

// ApproveDualControl は二者承認の申請を承認し、操作を行う（管理者。申請した人以外。人の統合は申請した人もできる）。
func (h *IdentityHandler) ApproveDualControl(ctx context.Context, req api.ApproveDualControlRequestObject) (api.ApproveDualControlResponseObject, error) {
	m, _, _ := h.meta(ctx)
	if err := h.Svc.ApproveDual(ctx, port.PrincipalFrom(ctx), uuid.UUID(req.Id), m); err != nil {
		return nil, err
	}
	return api.ApproveDualControl204Response{}, nil
}

// RejectDualControl は二者承認の申請を却下する（管理者）。
func (h *IdentityHandler) RejectDualControl(ctx context.Context, req api.RejectDualControlRequestObject) (api.RejectDualControlResponseObject, error) {
	m, _, _ := h.meta(ctx)
	if err := h.Svc.RejectDual(ctx, port.PrincipalFrom(ctx), uuid.UUID(req.Id), m); err != nil {
		return nil, err
	}
	return api.RejectDualControl204Response{}, nil
}

func toDual(d idapp.DualRequest) api.DualRequest {
	out := api.DualRequest{
		Action: api.DualRequestAction(d.Action), Id: openapi_types.UUID(d.ID),
		RequestedAt: d.RequestedAt, RequestedBy: openapi_types.UUID(d.RequestedBy),
		Status: api.DualRequestStatus(d.Status), DecidedAt: d.DecidedAt,
	}
	if d.Note != "" {
		note := d.Note
		out.Note = &note
	}
	if d.Action == domain.ActionPersonMerge {
		keep, drop := openapi_types.UUID(d.Keep), openapi_types.UUID(d.Drop)
		out.Keep, out.Drop = &keep, &drop
		// 古い申請には名前がない（省く。画面は id を出す）
		out.KeepName, out.KeepEmail = optString(d.KeepName), optString(d.KeepEmail)
		out.DropName, out.DropEmail = optString(d.DropName), optString(d.DropEmail)
	}
	if d.ApprovedBy != nil {
		a := openapi_types.UUID(*d.ApprovedBy)
		out.ApprovedBy = &a
	}
	return out
}

// optString は空の文字列を nil にする（応答の項目を省くため）
func optString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
