package app

import (
	"context"
	"net/http"
	"strconv"

	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/services/system/internal/api"
	dirapp "github.com/fumikun/hr/services/system/internal/directory/app"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// csvDownload は CSV を添付として返す（10-FR-62）。
// Content-Disposition で名前を付け、nosniff と no-store をつける（個人の情報を共有のキャッシュに残さない）。
type csvDownload struct {
	name string
	body []byte
}

func (d csvDownload) write(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", httpx.ContentDisposition("attachment", d.name))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(d.body)))
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(d.body)
	return err
}

// 書き出しの四つの応答。生成された応答の型はオペレーションごとに Visit の名前が違うので、ここで合わせる。
func (d csvDownload) VisitExportPeopleCsvResponse(w http.ResponseWriter) error { return d.write(w) }
func (d csvDownload) VisitExportStaffCsvResponse(w http.ResponseWriter) error  { return d.write(w) }
func (d csvDownload) VisitExportParticipationsCsvResponse(w http.ResponseWriter) error {
	return d.write(w)
}
func (d csvDownload) VisitExportMembershipsCsvResponse(w http.ResponseWriter) error {
	return d.write(w)
}

// ExportPeopleCsv は年度の人の CSV（管理者。10-FR-62）
func (h *DirectoryHandler) ExportPeopleCsv(ctx context.Context, req api.ExportPeopleCsvRequestObject) (api.ExportPeopleCsvResponseObject, error) {
	all := req.Params.All != nil && *req.Params.All
	body, err := h.Svc.ExportPeopleCSV(ctx, req.Id, all)
	if err != nil {
		return nil, err
	}
	return csvDownload{name: "people.csv", body: body}, nil
}

// ExportStaffCsv は年度のスタッフの所属の CSV（管理者。10-FR-62）
func (h *DirectoryHandler) ExportStaffCsv(ctx context.Context, req api.ExportStaffCsvRequestObject) (api.ExportStaffCsvResponseObject, error) {
	body, err := h.Svc.ExportStaffCSV(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return csvDownload{name: "staff.csv", body: body}, nil
}

// ExportParticipationsCsv は年度の参加の CSV（管理者。10-FR-62）
func (h *DirectoryHandler) ExportParticipationsCsv(ctx context.Context, req api.ExportParticipationsCsvRequestObject) (api.ExportParticipationsCsvResponseObject, error) {
	body, err := h.Svc.ExportParticipationsCSV(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return csvDownload{name: "participations.csv", body: body}, nil
}

// ExportMembershipsCsv は年度の所属の CSV（管理者。10-FR-62）
func (h *DirectoryHandler) ExportMembershipsCsv(ctx context.Context, req api.ExportMembershipsCsvRequestObject) (api.ExportMembershipsCsvResponseObject, error) {
	body, err := h.Svc.ExportMembershipsCSV(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return csvDownload{name: "memberships.csv", body: body}, nil
}

// ListPeopleByOrganization は年度の人を団体ごとに並べる（管理者。10-FR-71）
func (h *DirectoryHandler) ListPeopleByOrganization(ctx context.Context, req api.ListPeopleByOrganizationRequestObject) (api.ListPeopleByOrganizationResponseObject, error) {
	var f dirapp.PeopleFilter
	if req.Params.Kind != nil {
		k := domain.Kind(*req.Params.Kind)
		f.Kind = &k
	}
	if req.Params.OrganizationId != nil {
		id := *req.Params.OrganizationId
		f.OrganizationID = &id
	}
	if req.Params.Role != nil {
		r := domain.Role(*req.Params.Role)
		f.Role = &r
	}
	unaffiliated := req.Params.UnaffiliatedStudents != nil && *req.Params.UnaffiliatedStudents
	groups, err := h.Svc.PeopleByOrganization(ctx, req.Id, f, unaffiliated)
	if err != nil {
		return nil, err
	}
	out := make(api.ListPeopleByOrganization200JSONResponse, 0, len(groups))
	for _, g := range groups {
		ag := api.PeopleGroup{Members: make([]api.PeopleGroupMember, 0, len(g.Members))}
		if g.Organization != nil {
			ag.Organization = &api.PeopleGroupOrganization{Id: g.Organization.ID, Name: g.Organization.Name, Kind: api.PeopleGroupOrganizationKind(g.Organization.Kind)}
		}
		for _, m := range g.Members {
			am := api.PeopleGroupMember{
				PersonId: m.Person.ID, DisplayName: m.Person.DisplayName, Kana: m.Person.Kana,
				Grade: m.Person.Grade, ClassName: m.Person.ClassName,
				Participations: make([]api.PeopleGroupParticipation, 0, len(m.Participations)),
			}
			for _, p := range m.Participations {
				am.Participations = append(am.Participations, api.PeopleGroupParticipation{
					ParticipationId: p.ParticipationID, Kind: api.PeopleGroupParticipationKind(p.Kind), Role: api.PeopleGroupParticipationRole(p.Role),
				})
			}
			ag.Members = append(ag.Members, am)
		}
		out = append(out, ag)
	}
	return out, nil
}
