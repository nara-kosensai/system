package app

import (
	"context"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/fumikun/hr/services/system/internal/api"
)

// ListOrganizations は団体の一覧（管理者。10-FR-20）。
func (h *DirectoryHandler) ListOrganizations(ctx context.Context, _ api.ListOrganizationsRequestObject) (api.ListOrganizationsResponseObject, error) {
	list, err := h.Svc.Organizations(ctx)
	if err != nil {
		return nil, err
	}
	out := make(api.ListOrganizations200JSONResponse, 0, len(list))
	for _, o := range list {
		out = append(out, api.Organization{Id: o.ID, Name: o.Name, Kind: api.OrganizationKind(o.Kind)})
	}
	return out, nil
}

// ListFiscalYearParticipations は年度の参加の一覧（管理者。10-FR-21・30）。
func (h *DirectoryHandler) ListFiscalYearParticipations(ctx context.Context, req api.ListFiscalYearParticipationsRequestObject) (api.ListFiscalYearParticipationsResponseObject, error) {
	list, err := h.Svc.YearParticipations(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	text := func(s string) *string {
		if s == "" {
			return nil
		}
		return &s
	}
	out := make(api.ListFiscalYearParticipations200JSONResponse, 0, len(list))
	for _, p := range list {
		item := api.ParticipationListItem{
			Id: p.ID, OrganizationId: p.OrganizationID, OrganizationName: p.OrganizationName,
			Kind: api.ParticipationListItemKind(p.Kind), Name: p.Name, Status: api.ParticipationListItemStatus(p.Status),
			StatusReason: text(p.StatusReason), Location: p.Location, OwnerDepartmentName: text(p.OwnerDepartmentName),
			CustomerCode: text(p.CustomerCode), MemberCount: p.MemberCount, AdvisorCount: p.AdvisorCount, Version: p.Version,
		}
		if p.OwnerDepartmentID != nil {
			id := openapi_types.UUID(*p.OwnerDepartmentID)
			item.OwnerDepartmentId = &id
		}
		out = append(out, item)
	}
	return out, nil
}
