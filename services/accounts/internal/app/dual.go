package app

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/fumikun/hr/services/accounts/internal/api"
	idapp "github.com/fumikun/hr/services/accounts/internal/identity/app"
	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
	"github.com/fumikun/hr/services/accounts/internal/identity/port"
)

// RequestPersonTotpReset は認証アプリの解除を申請する（管理者。05-FR-16）。承認は別の管理者が行う。
func (h *IdentityHandler) RequestPersonTotpReset(ctx context.Context, req api.RequestPersonTotpResetRequestObject) (api.RequestPersonTotpResetResponseObject, error) {
	if err := h.enabled(); err != nil {
		return nil, err
	}
	m, _, _ := h.meta(ctx)
	note := ""
	if req.Body.Note != nil {
		note = *req.Body.Note
	}
	d, err := h.Svc.RequestTOTPReset(ctx, port.PrincipalFrom(ctx), uuid.UUID(req.Id), string(req.Body.Verification), note, m)
	if err != nil {
		return nil, err
	}
	return api.RequestPersonTotpReset201JSONResponse(toDual(*d)), nil
}

// ListDualControl は決まっていない二者承認の申請を返す（管理者）。
func (h *IdentityHandler) ListDualControl(ctx context.Context, _ api.ListDualControlRequestObject) (api.ListDualControlResponseObject, error) {
	if err := h.enabled(); err != nil {
		return nil, err
	}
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

// ApproveDualControl は二者承認の申請を承認し、操作を行う（管理者。申請した人以外）。
func (h *IdentityHandler) ApproveDualControl(ctx context.Context, req api.ApproveDualControlRequestObject) (api.ApproveDualControlResponseObject, error) {
	if err := h.enabled(); err != nil {
		return nil, err
	}
	m, _, _ := h.meta(ctx)
	if err := h.Svc.ApproveDual(ctx, port.PrincipalFrom(ctx), uuid.UUID(req.Id), m); err != nil {
		return nil, err
	}
	return api.ApproveDualControl204Response{}, nil
}

// RejectDualControl は二者承認の申請を却下する（管理者）。
func (h *IdentityHandler) RejectDualControl(ctx context.Context, req api.RejectDualControlRequestObject) (api.RejectDualControlResponseObject, error) {
	if err := h.enabled(); err != nil {
		return nil, err
	}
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
	// 回復と認証アプリの解除は、対象の人と本人確認の方法を持つ
	switch d.Action {
	case domain.ActionPersonTOTPReset:
		person := openapi_types.UUID(d.Person)
		out.PersonId = &person
		v := api.DualRequestVerification(d.Verification)
		out.Verification = &v
	}
	dualDetails(&out, d)
	if d.ApprovedBy != nil {
		a := openapi_types.UUID(*d.ApprovedBy)
		out.ApprovedBy = &a
	}
	return out
}

// dualDetails は申請の中身を、承認の画面に出す形にする。中身（Data）は、申請のときの入力そのもので、
// 秘密（クライアントの秘密・鍵の秘密）は入らない。秘密は承認のあとに作られ、申請した人だけが取り出す。
// 中身が読めなければ、そこだけ空にして一覧は返す。
func dualDetails(out *api.DualRequest, d idapp.DualRequest) {
	if d.PersonName != "" {
		name := d.PersonName
		out.PersonName = &name
	}
	switch d.Action {
	case "oidc.client.create", "oidc.client.update":
		var r struct {
			ClientID string `json:"clientId"`
			api.OidcClientInput
		}
		if json.Unmarshal(d.Data, &r) != nil {
			return
		}
		id := r.ClientID
		if id == "" && r.Id != nil {
			id = *r.Id
		}
		if id != "" {
			out.ClientId = &id
		}
		in := r.OidcClientInput
		out.Client = &in
	case "oidc.client.delete":
		var r struct {
			ClientID string `json:"clientId"`
		}
		if json.Unmarshal(d.Data, &r) == nil && r.ClientID != "" {
			id := r.ClientID
			out.ClientId = &id
		}
	case "saml.sp.create", "saml.sp.update":
		var r struct {
			SpID *openapi_types.UUID `json:"spId"`
			api.SamlSpInput
		}
		if json.Unmarshal(d.Data, &r) != nil {
			return
		}
		out.SpId = r.SpID
		in := r.SamlSpInput
		out.Sp = &in
	case "saml.key.activate":
		var r struct {
			KeyID openapi_types.UUID `json:"keyId"`
		}
		if json.Unmarshal(d.Data, &r) == nil {
			id := r.KeyID
			out.KeyId = &id
		}
	}
}
