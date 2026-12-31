package app

import (
	"context"

	"github.com/google/uuid"

	accountingdomain "github.com/fumikun/hr/services/system/internal/accounting/domain"
	"github.com/fumikun/hr/services/system/internal/api"
)

// ListAccountingTransferRequests は融通の依頼の一覧と、部署の名前。
func (h *AccountingHandler) ListAccountingTransferRequests(ctx context.Context, req api.ListAccountingTransferRequestsRequestObject) (api.ListAccountingTransferRequestsResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.Svc.Requests(ctx, a, req.Params.FiscalYearId)
	if err != nil {
		return nil, err
	}
	names, err := h.Svc.Store.DepartmentNames(ctx)
	if err != nil {
		return nil, err
	}
	out := api.ListAccountingTransferRequests200JSONResponse{Items: []api.AccountingTransferRequestItem{}}
	for _, r := range rows {
		out.Items = append(out.Items, api.AccountingTransferRequestItem{
			Id:           r.ID,
			Source:       string(r.Source),
			FromDeptId:   uuid.MustParse(r.From),
			FromDeptName: names[r.From],
			ToDeptId:     uuid.MustParse(r.To),
			ToDeptName:   names[r.To],
			AmountYen:    r.Amount,
			Reason:       r.Reason,
			Status:       api.AccountingTransferRequestItemStatus(r.Status),
		})
	}
	for id, name := range names {
		out.Departments = append(out.Departments, struct {
			Id   uuid.UUID `json:"id"`
			Name string    `json:"name"`
		}{Id: uuid.MustParse(id), Name: name})
	}
	return out, nil
}

// CreateAccountingTransferRequest は融通を頼む。
func (h *AccountingHandler) CreateAccountingTransferRequest(ctx context.Context, req api.CreateAccountingTransferRequestRequestObject) (api.CreateAccountingTransferRequestResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	r, err := h.Svc.RequestTransfer(ctx, a, b.FiscalYearId, accountingdomain.Source(b.Source), b.FromDeptId.String(), b.ToDeptId.String(), b.AmountYen, deref(b.Reason))
	if err != nil {
		return nil, err
	}
	return api.CreateAccountingTransferRequest201JSONResponse{Id: r.ID}, nil
}

// AcceptAccountingTransferRequest は融通の依頼を受ける。
func (h *AccountingHandler) AcceptAccountingTransferRequest(ctx context.Context, req api.AcceptAccountingTransferRequestRequestObject) (api.AcceptAccountingTransferRequestResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.Svc.AcceptRequest(ctx, a, req.Params.FiscalYearId, req.Id); err != nil {
		return nil, err
	}
	return api.AcceptAccountingTransferRequest204Response{}, nil
}

// DeclineAccountingTransferRequest は融通の依頼を断る。
func (h *AccountingHandler) DeclineAccountingTransferRequest(ctx context.Context, req api.DeclineAccountingTransferRequestRequestObject) (api.DeclineAccountingTransferRequestResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.Svc.DeclineRequest(ctx, a, req.Params.FiscalYearId, req.Id); err != nil {
		return nil, err
	}
	return api.DeclineAccountingTransferRequest204Response{}, nil
}
