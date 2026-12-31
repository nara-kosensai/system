package app

import (
	"context"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/fumikun/hr/services/system/internal/api"
	dirapp "github.com/fumikun/hr/services/system/internal/directory/app"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

// ListFiscalYears は年度の一覧（新しい順。10-FR-01）。
func (h *DirectoryHandler) ListFiscalYears(ctx context.Context, _ api.ListFiscalYearsRequestObject) (api.ListFiscalYearsResponseObject, error) {
	list, err := h.Svc.ListFiscalYears(ctx)
	if err != nil {
		return nil, err
	}
	out := make(api.ListFiscalYears200JSONResponse, 0, len(list))
	for _, fy := range list {
		out = append(out, toFiscalYear(fy))
	}
	return out, nil
}

// CreateFiscalYear は年度を作る（管理者。10-FR-01）。
func (h *DirectoryHandler) CreateFiscalYear(ctx context.Context, req api.CreateFiscalYearRequestObject) (api.CreateFiscalYearResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	fy, err := h.Svc.CreateFiscalYear(ctx, by.IsAdmin, req.Body.Number, datesOf(req.Body.Days), dateOf(req.Body.PrepFrom))
	if err != nil {
		return nil, err
	}
	return api.CreateFiscalYear201JSONResponse(toFiscalYear(fy)), nil
}

// GetFiscalYear は年度を一件返す（10-FR-01）。
func (h *DirectoryHandler) GetFiscalYear(ctx context.Context, req api.GetFiscalYearRequestObject) (api.GetFiscalYearResponseObject, error) {
	fy, err := h.Svc.GetFiscalYear(ctx, uuid.UUID(req.Id))
	if err != nil {
		return nil, err
	}
	return api.GetFiscalYear200JSONResponse(toFiscalYear(*fy)), nil
}

// UpdateFiscalYear は年度の会期・準備期間を変える（管理者。10-FR-01）。
func (h *DirectoryHandler) UpdateFiscalYear(ctx context.Context, req api.UpdateFiscalYearRequestObject) (api.UpdateFiscalYearResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	var patch dirapp.FiscalYearPatch
	if req.Body.Days != nil {
		ds := datesOf(req.Body.Days)
		patch.Days = &ds
	}
	patch.PrepFrom = dateOf(req.Body.PrepFrom)
	fy, err := h.Svc.UpdateFiscalYear(ctx, by.IsAdmin, uuid.UUID(req.Id), patch)
	if err != nil {
		return nil, err
	}
	return api.UpdateFiscalYear200JSONResponse(toFiscalYear(*fy)), nil
}

// ChangeFiscalYearStatus は年度の状態を変える（管理者。10-FR-01）。
func (h *DirectoryHandler) ChangeFiscalYearStatus(ctx context.Context, req api.ChangeFiscalYearStatusRequestObject) (api.ChangeFiscalYearStatusResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	fy, err := h.Svc.ChangeFiscalYearStatus(ctx, by.IsAdmin, uuid.UUID(req.Id), domain.FiscalYearStatus(req.Body.To))
	if err != nil {
		return nil, err
	}
	return api.ChangeFiscalYearStatus200JSONResponse(toFiscalYear(*fy)), nil
}

// MakeCurrentFiscalYear は今の年度を決める（管理者。10-FR-01）。
func (h *DirectoryHandler) MakeCurrentFiscalYear(ctx context.Context, req api.MakeCurrentFiscalYearRequestObject) (api.MakeCurrentFiscalYearResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if err := h.Svc.MakeCurrentFiscalYear(ctx, by.IsAdmin, uuid.UUID(req.Id)); err != nil {
		return nil, err
	}
	return api.MakeCurrentFiscalYear204Response{}, nil
}

// datesOf は API の日付の列を、ドメインの時刻の列にする。nil は nil のまま（指定なし）。
func datesOf(p *[]openapi_types.Date) []time.Time {
	if p == nil {
		return nil
	}
	out := make([]time.Time, 0, len(*p))
	for _, d := range *p {
		out = append(out, d.Time)
	}
	return out
}

// dateOf は API の日付を、ドメインの時刻にする。nil は nil のまま。
func dateOf(p *openapi_types.Date) *time.Time {
	if p == nil {
		return nil
	}
	t := p.Time
	return &t
}

func toFiscalYear(fy domain.FiscalYear) api.FiscalYear {
	days := make([]openapi_types.Date, 0, len(fy.Days))
	for _, d := range fy.Days {
		days = append(days, openapi_types.Date{Time: d})
	}
	out := api.FiscalYear{ApplicationDeadline: fy.ApplicationDeadline, CreatedAt: fy.CreatedAt, Days: days,
		Id: openapi_types.UUID(fy.ID), IsCurrent: fy.IsCurrent, Name: fy.Name, Number: fy.Number,
		Status: api.FiscalYearStatus(fy.Status)}
	if fy.PrepFrom != nil {
		p := openapi_types.Date{Time: *fy.PrepFrom}
		out.PrepFrom = &p
	}
	return out
}
