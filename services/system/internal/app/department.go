package app

import (
	"context"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/fumikun/hr/services/system/internal/api"
	"github.com/fumikun/hr/services/system/internal/directory/app"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

// ListDepartments は年度ごとの部門の一覧（管理者。10-FR-02）。
func (h *DirectoryHandler) ListDepartments(ctx context.Context, req api.ListDepartmentsRequestObject) (api.ListDepartmentsResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	list, err := h.Svc.Departments(ctx, by.IsAdmin, uuid.UUID(req.Params.FiscalYearId))
	if err != nil {
		return nil, err
	}
	out := make(api.ListDepartments200JSONResponse, 0, len(list))
	for _, d := range list {
		out = append(out, toDepartment(d))
	}
	return out, nil
}

// CreateDepartment は部門を作る（管理者。10-FR-02）。
func (h *DirectoryHandler) CreateDepartment(ctx context.Context, req api.CreateDepartmentRequestObject) (api.CreateDepartmentResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	var parent *uuid.UUID
	if req.Body.ParentId != nil {
		p := uuid.UUID(*req.Body.ParentId)
		parent = &p
	}
	id, err := h.Svc.CreateDepartment(ctx, by.IsAdmin, req.Body.Name, parent)
	if err != nil {
		return nil, err
	}
	return api.CreateDepartment201JSONResponse{Id: openapi_types.UUID(id)}, nil
}

// SetDepartmentEdition は年度ごとに部門を有効・無効にする（管理者。10-FR-02）。
func (h *DirectoryHandler) SetDepartmentEdition(ctx context.Context, req api.SetDepartmentEditionRequestObject) (api.SetDepartmentEditionResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if err := h.Svc.SetDepartmentActive(ctx, by.IsAdmin, uuid.UUID(req.Id), uuid.UUID(req.FiscalYearId), req.Body.Active); err != nil {
		return nil, err
	}
	return api.SetDepartmentEdition204Response{}, nil
}

// ListStaffAssignments はスタッフの所属の一覧（管理者。10-FR-03）。
func (h *DirectoryHandler) ListStaffAssignments(ctx context.Context, req api.ListStaffAssignmentsRequestObject) (api.ListStaffAssignmentsResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	var dept *uuid.UUID
	if req.Params.DepartmentId != nil {
		d := uuid.UUID(*req.Params.DepartmentId)
		dept = &d
	}
	list, err := h.Svc.StaffOf(ctx, by.IsAdmin, uuid.UUID(req.Params.FiscalYearId), dept)
	if err != nil {
		return nil, err
	}
	out := make(api.ListStaffAssignments200JSONResponse, 0, len(list))
	for _, s := range list {
		out = append(out, toStaff(s))
	}
	return out, nil
}

// CreateStaffAssignment はスタッフの所属を作る（管理者。10-FR-03）。
func (h *DirectoryHandler) CreateStaffAssignment(ctx context.Context, req api.CreateStaffAssignmentRequestObject) (api.CreateStaffAssignmentResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	id, err := h.Svc.AssignStaff(ctx, by.IsAdmin, uuid.UUID(req.Body.PersonId), uuid.UUID(req.Body.FiscalYearId),
		uuid.UUID(req.Body.DepartmentId), string(req.Body.Position))
	if err != nil {
		return nil, err
	}
	return api.CreateStaffAssignment201JSONResponse{Id: openapi_types.UUID(id)}, nil
}

// RemoveStaffAssignment はスタッフの所属を外す（管理者。10-FR-03）。
func (h *DirectoryHandler) RemoveStaffAssignment(ctx context.Context, req api.RemoveStaffAssignmentRequestObject) (api.RemoveStaffAssignmentResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if err := h.Svc.RemoveStaff(ctx, by.IsAdmin, uuid.UUID(req.Id)); err != nil {
		return nil, err
	}
	return api.RemoveStaffAssignment204Response{}, nil
}

func toDepartment(d app.Department) api.Department {
	out := api.Department{Active: d.Active, Id: openapi_types.UUID(d.ID), Name: d.Name, Sort: d.Sort}
	if d.Parent != nil {
		p := openapi_types.UUID(*d.Parent)
		out.ParentId = &p
	}
	return out
}

func toStaff(s app.StaffAssignment) api.StaffAssignment {
	return api.StaffAssignment{CreatedAt: s.CreatedAt, DepartmentId: openapi_types.UUID(s.DepartmentID),
		FiscalYearId: openapi_types.UUID(s.FiscalYearID), Id: openapi_types.UUID(s.ID),
		PersonId: openapi_types.UUID(s.PersonID), Position: api.StaffAssignmentPosition(s.Position)}
}

// RolloverStaff は前年のスタッフの所属を、この年度へ写す（管理者。10-FR-04）。
func (h *DirectoryHandler) RolloverStaff(ctx context.Context, req api.RolloverStaffRequestObject) (api.RolloverStaffResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	res, err := h.Svc.RollOverStaff(ctx, by.IsAdmin, uuid.UUID(req.Body.FromFiscalYearId), uuid.UUID(req.Id))
	if err != nil {
		return nil, err
	}
	return api.RolloverStaff200JSONResponse{Copied: res.Copied, Graduated: res.Graduated, Inactive: res.Inactive, Existing: res.Existing}, nil
}

// ListParticipationAdvisors は参加の担当教員（管理者。10-FR-21）。
func (h *DirectoryHandler) ListParticipationAdvisors(ctx context.Context, req api.ListParticipationAdvisorsRequestObject) (api.ListParticipationAdvisorsResponseObject, error) {
	ids, err := h.Svc.AdvisorsOf(ctx, uuid.UUID(req.Id))
	if err != nil {
		return nil, err
	}
	out := make(api.ListParticipationAdvisors200JSONResponse, 0, len(ids))
	for _, id := range ids {
		out = append(out, openapi_types.UUID(id))
	}
	return out, nil
}

// SetParticipationAdvisors は参加の担当教員を置き換える（管理者。10-FR-21・45）。
func (h *DirectoryHandler) SetParticipationAdvisors(ctx context.Context, req api.SetParticipationAdvisorsRequestObject) (api.SetParticipationAdvisorsResponseObject, error) {
	ids := make([]uuid.UUID, 0, len(req.Body.PersonIds))
	for _, id := range req.Body.PersonIds {
		ids = append(ids, uuid.UUID(id))
	}
	if err := h.Svc.SetAdvisors(ctx, uuid.UUID(req.Id), ids); err != nil {
		return nil, err
	}
	return api.SetParticipationAdvisors204Response{}, nil
}
