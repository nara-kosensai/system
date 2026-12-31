package app

import (
	"context"
	"errors"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/api"
	"github.com/fumikun/hr/services/system/internal/identity/port"
	"github.com/fumikun/hr/services/system/internal/org/adapter/out/pg"
	orgapp "github.com/fumikun/hr/services/system/internal/org/app"
	"github.com/fumikun/hr/services/system/internal/org/domain"
)

// ProvideOrg は組織図の Provider（旧 Hono の org。16-FR-50）。
func ProvideOrg(r *tx.PgxRunner, rec auditport.Recorder) *orgapp.Service {
	return &orgapp.Service{Store: pg.NewStore(r), Runner: r, Audit: rec}
}

// OrgHandler は組織図・自分の所属・組織の代表者の API。旧 URL は legacy_shift.go が書き換えて、ここに届ける。
type OrgHandler struct {
	Svc *orgapp.Service
	Aff *Affiliation
}

func orgActor(ctx context.Context) orgapp.Actor {
	a := orgapp.Actor{RequestID: httpx.RequestID(ctx)}
	if p := port.PrincipalFrom(ctx); p != nil {
		a.Person, a.Session = p.PersonID, p.SessionID
	}
	return a
}

func membersDTO(ms []domain.Member) []api.OrgMember {
	out := make([]api.OrgMember, 0, len(ms))
	for _, m := range ms {
		alsoIn := m.AlsoIn
		if alsoIn == nil {
			alsoIn = []string{}
		}
		out = append(out, api.OrgMember{Id: m.ID, PersonId: (*uuid.UUID)(m.PersonID), Name: m.Name, AlsoIn: alsoIn, Position: m.Position})
	}
	return out
}

func orgChartDTO(c domain.Chart) api.OrgChart {
	var out api.OrgChart
	if c.Representative != nil {
		m := membersDTO([]domain.Member{*c.Representative})[0]
		out.Representative = &m
	}
	out.Deputies = membersDTO(c.Deputies)
	out.DirectReports = membersDTO(c.DirectReports)
	out.Unassigned = membersDTO(c.Unassigned)
	out.Departments = make([]api.OrgDepartment, 0, len(c.Departments))
	for _, d := range c.Departments {
		dd := api.OrgDepartment{Id: d.ID, Name: d.Name, Managers: membersDTO(d.Managers), Members: membersDTO(d.Members)}
		dd.Units = make([]api.OrgUnit, 0, len(d.Units))
		for _, u := range d.Units {
			dd.Units = append(dd.Units, api.OrgUnit{Id: u.ID, Name: u.Name, Managers: membersDTO(u.Managers), Members: membersDTO(u.Members)})
		}
		out.Departments = append(out.Departments, dd)
	}
	out.Totals.People, out.Totals.Managers, out.Totals.General = c.Totals.People, c.Totals.Managers, c.Totals.General
	return out
}

func (h *OrgHandler) GetMyProfile(ctx context.Context, _ api.GetMyProfileRequestObject) (api.GetMyProfileResponseObject, error) {
	uid, ok := legacyUserID(ctx)
	if !ok {
		unauthorizedLegacy(ctx)
		return nil, nil
	}
	roles, err := h.Svc.Profile(ctx, uid)
	if err != nil {
		return nil, err
	}
	var out api.OrgProfile
	out.Roles = []struct {
		Department string                  `json:"department"`
		Kind       api.OrgProfileRolesKind `json:"kind"`
		Position   *string                 `json:"position"`
		Unit       *string                 `json:"unit"`
	}{}
	for _, r := range roles {
		out.Roles = append(out.Roles, struct {
			Department string                  `json:"department"`
			Kind       api.OrgProfileRolesKind `json:"kind"`
			Position   *string                 `json:"position"`
			Unit       *string                 `json:"unit"`
		}{Department: r.Department, Kind: api.OrgProfileRolesKind(r.Kind), Position: r.Position, Unit: r.Unit})
	}
	return api.GetMyProfile200JSONResponse(out), nil
}

func (h *OrgHandler) GetOrgChart(ctx context.Context, _ api.GetOrgChartRequestObject) (api.GetOrgChartResponseObject, error) {
	if ok, err := h.Aff.allow(ctx); err != nil || !ok {
		return nil, err
	}
	c, err := h.Svc.Chart(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetOrgChart200JSONResponse(orgChartDTO(c)), nil
}

func (h *OrgHandler) SetOrgLeadership(ctx context.Context, req api.SetOrgLeadershipRequestObject) (api.SetOrgLeadershipResponseObject, error) {
	if req.Body == nil {
		return api.SetOrgLeadership400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	in := domain.Leadership{RepresentativeID: req.Body.RepresentativeId, DeputyIDs: req.Body.DeputyIds}
	if req.Body.DirectReports != nil {
		for _, r := range *req.Body.DirectReports {
			in.DirectReports = append(in.DirectReports, domain.DirectReport{UserID: r.UserId, Title: r.Title})
		}
	}
	l, err := h.Svc.SetLeadership(ctx, orgActor(ctx), in)
	var le *orgapp.LeadershipError
	switch {
	case err == nil:
		return api.SetOrgLeadership200JSONResponse(leadershipDTO(l)), nil
	case errors.As(err, &le):
		return api.SetOrgLeadership400JSONResponse{LegacyErrorJSONResponse: legacyErr(le.Code)}, nil
	}
	return nil, err
}

func leadershipDTO(l domain.Leadership) api.OrgLeadership {
	drs := []struct {
		Title  *string `json:"title"`
		UserId int     `json:"userId"`
	}{}
	for _, r := range l.DirectReports {
		drs = append(drs, struct {
			Title  *string `json:"title"`
			UserId int     `json:"userId"`
		}{Title: r.Title, UserId: r.UserID})
	}
	deputies := l.DeputyIDs
	if deputies == nil {
		deputies = []int{}
	}
	return api.OrgLeadership{RepresentativeId: l.RepresentativeID, DeputyIds: deputies, DirectReports: &drs}
}
