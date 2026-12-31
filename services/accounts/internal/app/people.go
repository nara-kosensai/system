package app

import (
	"context"

	types "github.com/oapi-codegen/runtime/types"

	"github.com/fumikun/hr/services/accounts/internal/api"
	"github.com/fumikun/hr/services/accounts/internal/identity/port"
)

// SearchPeople は名前かメールで人を探す（管理者だけ。認証アプリの解除の対象を選ぶため）。
func (h *IdentityHandler) SearchPeople(ctx context.Context, req api.SearchPeopleRequestObject) (api.SearchPeopleResponseObject, error) {
	if err := h.enabled(); err != nil {
		return nil, err
	}
	hits, err := h.Svc.SearchPeople(ctx, port.PrincipalFrom(ctx), req.Params.Q)
	if err != nil {
		return nil, err
	}
	out := make(api.SearchPeople200JSONResponse, 0, len(hits))
	for _, x := range hits {
		out = append(out, api.PersonHit{Id: types.UUID(x.ID), Name: x.Name, Email: x.Email})
	}
	return out, nil
}
