package app

import (
	"context"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/services/accounts/internal/api"
	authz "github.com/fumikun/hr/services/accounts/internal/authz/port"
	idapp "github.com/fumikun/hr/services/accounts/internal/identity/app"
)

// ProvisionHandler は KOS（services/system）からの人の作成・更新・停止・再開（内部 API）。
// 呼べるのはサービスの token（accounts:account.provision）だけ。人の Cookie は使えない（internal_auth.go）。
type ProvisionHandler struct {
	Svc *idapp.Service
}

// serviceClientID は内部 API の呼び出し元（token の client_id）。bearer を確かめた後に入るので、空はありえない。
func serviceClientID(ctx context.Context) string {
	if sp := authz.ServiceFrom(ctx); sp != nil {
		return sp.ClientID
	}
	return ""
}

func provisionMeta(ctx context.Context) idapp.Meta {
	return idapp.Meta{RequestID: httpx.RequestID(ctx)}
}

// ProvisionAccount は人を作るか、メールと表示名を更新する。
func (h *ProvisionHandler) ProvisionAccount(ctx context.Context, req api.ProvisionAccountRequestObject) (api.ProvisionAccountResponseObject, error) {
	created, err := h.Svc.Provision(ctx, serviceClientID(ctx), uuid.UUID(req.PersonId), req.Body.Email, req.Body.DisplayName, provisionMeta(ctx))
	if err != nil {
		return nil, err
	}
	return api.ProvisionAccount200JSONResponse{Id: req.PersonId, Created: created}, nil
}

// SuspendAccount は人を停止する（全セッションを失効させる）。
func (h *ProvisionHandler) SuspendAccount(ctx context.Context, req api.SuspendAccountRequestObject) (api.SuspendAccountResponseObject, error) {
	if err := h.Svc.ProvisionSuspend(ctx, serviceClientID(ctx), uuid.UUID(req.PersonId), provisionMeta(ctx)); err != nil {
		return nil, err
	}
	return api.SuspendAccount204Response{}, nil
}

// WithdrawAccount は KOS の要求で人を退会させる（匿名化。冪等）。
func (h *ProvisionHandler) WithdrawAccount(ctx context.Context, req api.WithdrawAccountRequestObject) (api.WithdrawAccountResponseObject, error) {
	if err := h.Svc.ProvisionWithdraw(ctx, serviceClientID(ctx), uuid.UUID(req.PersonId), provisionMeta(ctx)); err != nil {
		return nil, err
	}
	return api.WithdrawAccount204Response{}, nil
}

// ActivateAccount は停止を解く。
func (h *ProvisionHandler) ActivateAccount(ctx context.Context, req api.ActivateAccountRequestObject) (api.ActivateAccountResponseObject, error) {
	if err := h.Svc.ProvisionActivate(ctx, serviceClientID(ctx), uuid.UUID(req.PersonId), provisionMeta(ctx)); err != nil {
		return nil, err
	}
	return api.ActivateAccount204Response{}, nil
}

// PutRetainedPersons は KOS の「次の年度もまだ使う」人の一覧を、全体で置き換える（03-FR-72）。
func (h *ProvisionHandler) PutRetainedPersons(ctx context.Context, req api.PutRetainedPersonsRequestObject) (api.PutRetainedPersonsResponseObject, error) {
	ids := make([]uuid.UUID, 0, len(req.Body.PersonIds))
	for _, id := range req.Body.PersonIds {
		ids = append(ids, uuid.UUID(id))
	}
	if err := h.Svc.PutRetained(ctx, serviceClientID(ctx), req.Body.GeneratedAt, ids, provisionMeta(ctx)); err != nil {
		return nil, err
	}
	return api.PutRetainedPersons204Response{}, nil
}
