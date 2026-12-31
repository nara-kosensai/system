package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/wire"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/outbox"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/api"
	relpolicy "github.com/fumikun/hr/services/system/internal/authz"
	"github.com/fumikun/hr/services/system/internal/directory/adapter/out/pg"
	dirapp "github.com/fumikun/hr/services/system/internal/directory/app"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
	subapp "github.com/fumikun/hr/services/system/internal/documents/submission/app"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

// DirectorySet は人・団体・参加の台帳（SPEC-10）の Provider。
var DirectorySet = wire.NewSet(
	ProvideDirectory,
	wire.Struct(new(DirectoryHandler), "*"),
)

// ProvideDirectory は台帳のユースケースを組み立てる。必要書類は提出の仕組みから読む（10-FR-31）。
// 提出のサービスは PendingRequired を持つので、そのまま RequiredDocuments になる。
func ProvideDirectory(r *tx.PgxRunner, c clock.Clock, ob outbox.Publisher, docs *subapp.Service) *dirapp.Service {
	st := pg.NewStore(r)
	return &dirapp.Service{Store: st, Now: c.Now, Events: ob,
		Depts: st, Years: st, Advisors: st, Exports: st, Documents: docs}
}

// DirectoryHandler は /api/v1/organizations・/api/v1/participations（SPEC-10、管理者）。
type DirectoryHandler struct {
	Svc   *dirapp.Service
	Audit auditport.Recorder
	Log   *slog.Logger
	// Rels は参加の関係（所管部門・管理者）を引く。追加項目の答えの扱いを決めるのに使う（10-FR-21）
	Rels relpolicy.Resolver
}

func (h *DirectoryHandler) CreateOrganization(ctx context.Context, req api.CreateOrganizationRequestObject) (api.CreateOrganizationResponseObject, error) {
	id, err := h.Svc.CreateOrganization(ctx, req.Body.Name, string(req.Body.Kind))
	if err != nil {
		return nil, err
	}
	return api.CreateOrganization201JSONResponse{Id: id}, nil
}

func (h *DirectoryHandler) CreateParticipation(ctx context.Context, req api.CreateParticipationRequestObject) (api.CreateParticipationResponseObject, error) {
	id, err := h.Svc.CreateParticipation(ctx, req.Body.OrganizationId, req.Body.FiscalYearId, domain.Kind(req.Body.Kind), req.Body.Name)
	if err != nil {
		return nil, err
	}
	return api.CreateParticipation201JSONResponse{Id: id}, nil
}

func (h *DirectoryHandler) GetParticipation(ctx context.Context, req api.GetParticipationRequestObject) (api.GetParticipationResponseObject, error) {
	p, err := h.Svc.Get(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	out := api.GetParticipation200JSONResponse(participationView(p))
	prior, err := h.Svc.PriorRecords(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	out.PriorRecords = &[]api.PriorRecord{}
	for _, r := range prior {
		pr := api.PriorRecord{FiscalYearNumber: r.FiscalYearNumber, Kind: api.PriorRecordKind(r.Kind), Name: r.Name, Status: api.PriorRecordStatus(r.Status)}
		if r.Reason != "" {
			reason := r.Reason
			pr.Reason = &reason
		}
		*out.PriorRecords = append(*out.PriorRecords, pr)
	}
	if p.StatusReason != "" {
		r := p.StatusReason
		out.StatusReason = &r
	}
	return out, nil
}

// participationView は参加の応答（項目・版・追加項目）を作る。前年の記録などは含まない。
func participationView(p *dirapp.Participation) api.ParticipationView {
	extra := map[string]any{}
	if len(p.Extra) > 0 {
		// 保存されているのは JSON のオブジェクト（書くときに検証済み）
		_ = json.Unmarshal(p.Extra, &extra)
	}
	v := api.ParticipationView{
		Id: p.ID, OrganizationId: p.OrganizationID, FiscalYearId: p.FiscalYearID,
		Kind: api.ParticipationViewKind(p.Kind), Name: p.Name, Status: api.ParticipationViewStatus(p.Status),
		Location: p.Location, Extra: extra, Version: p.Version,
	}
	if p.OwnerDepartmentID != nil {
		id := openapi_types.UUID(*p.OwnerDepartmentID)
		v.OwnerDepartmentId = &id
	}
	if p.CustomerCode != "" {
		code := p.CustomerCode
		v.CustomerCode = &code
	}
	if p.StatusReason != "" {
		r := p.StatusReason
		v.StatusReason = &r
	}
	return v
}

// UpdateParticipation は参加の項目を変える（管理者。10-FR-21）。If-Match は読んだ版。
func (h *DirectoryHandler) UpdateParticipation(ctx context.Context, req api.UpdateParticipationRequestObject) (api.UpdateParticipationResponseObject, error) {
	v, err := parseVersionHeader(req.Params.IfMatch)
	if err != nil {
		return nil, err
	}
	var patch dirapp.ParticipationPatch
	if req.Body != nil {
		patch.Name = req.Body.Name
		patch.Location = req.Body.Location
		patch.CustomerCode = req.Body.CustomerCode
		if req.Body.OwnerDepartmentId != nil {
			id := uuid.UUID(*req.Body.OwnerDepartmentId)
			patch.OwnerDepartmentID = &id
		}
		if req.Body.Extra != nil {
			raw, err := json.Marshal(*req.Body.Extra)
			if err != nil {
				return nil, err
			}
			patch.Extra = raw
		}
	}
	p, err := h.Svc.UpdateParticipation(ctx, req.Id, v, patch)
	if err != nil {
		return nil, err
	}
	return api.UpdateParticipation200JSONResponse(participationView(p)), nil
}

func (h *DirectoryHandler) ChangeParticipationStatus(ctx context.Context, req api.ChangeParticipationStatusRequestObject) (api.ChangeParticipationStatusResponseObject, error) {
	reason := ""
	if req.Body.Reason != nil {
		reason = *req.Body.Reason
	}
	to := domain.Status(req.Body.Status)
	if to == domain.Ready && req.Body.AcceptShortage != nil && *req.Body.AcceptShortage {
		if err := h.Svc.ReadyDespiteShortage(ctx, req.Id); err != nil {
			return nil, err
		}
		return api.ChangeParticipationStatus204Response{}, nil
	}
	if err := h.Svc.ChangeStatus(ctx, req.Id, to, reason); err != nil {
		return nil, err
	}
	return api.ChangeParticipationStatus204Response{}, nil
}

func (h *DirectoryHandler) ListParticipationMemberships(ctx context.Context, req api.ListParticipationMembershipsRequestObject) (api.ListParticipationMembershipsResponseObject, error) {
	list, err := h.Svc.Memberships(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	out := make(api.ListParticipationMemberships200JSONResponse, 0, len(list))
	for _, m := range list {
		out = append(out, api.Membership{Id: m.ID, PersonId: m.PersonID, Role: api.MembershipRole(m.Role)})
	}
	return out, nil
}

func (h *DirectoryHandler) AddParticipationMembership(ctx context.Context, req api.AddParticipationMembershipRequestObject) (api.AddParticipationMembershipResponseObject, error) {
	id, err := h.Svc.AddMembershipBy(ctx, port.PrincipalFrom(ctx).IsAdmin, req.Id, req.Body.PersonId, domain.Role(req.Body.Role))
	if err != nil {
		return nil, err
	}
	return api.AddParticipationMembership201JSONResponse{Id: id}, nil
}

// SearchParticipationPeople は、構成員に足す人を探す（10-FR-72）。返すのは名字だけ。
func (h *DirectoryHandler) SearchParticipationPeople(ctx context.Context, req api.SearchParticipationPeopleRequestObject) (api.SearchParticipationPeopleResponseObject, error) {
	hits, err := h.Svc.SearchMembers(ctx, req.Id, req.Params.Q)
	if err != nil {
		return nil, err
	}
	out := make(api.SearchParticipationPeople200JSONResponse, 0, len(hits))
	for _, p := range hits {
		out = append(out, api.MemberHit{PersonId: p.PersonID, Surname: p.Surname, AlreadyMember: p.AlreadyMember})
	}
	return out, nil
}

// directoryProblem は台帳のエラーを応答に対応させる（problemOf から呼ぶ）。
// 違反したルールは rule-violation の title に含めず、rule の値を返す（10-FR-48 の詳細は次の PR）。
func directoryProblem(err error) (status int, typ, title string, ok bool) {
	var rv *domain.RuleViolation
	switch {
	case errors.As(err, &rv):
		return http.StatusConflict, "rule-violation", "does not meet the registration rules", true
	case errors.Is(err, domain.ErrInvalidTransition):
		return http.StatusConflict, "invalid-transition", "cannot change from this status", true
	case errors.Is(err, domain.ErrConflict):
		return http.StatusPreconditionFailed, "version-mismatch", "the participation was changed by someone else; reload and try again", true
	case errors.Is(err, domain.ErrInvalidInput):
		return http.StatusBadRequest, "invalid-input", "the value does not meet the rules", true
	case errors.Is(err, domain.ErrInvalidSchema):
		return http.StatusBadRequest, "invalid-schema", "the extra schema is not a valid JSON Schema", true
	case errors.Is(err, errBadVersion):
		return http.StatusBadRequest, "invalid-request", "the request is invalid", true
	case errors.Is(err, domain.ErrReasonRequired):
		return http.StatusBadRequest, "reason-required", "please enter a reason", true
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound, "not-found", "not found", true
	case errors.Is(err, domain.ErrForbidden):
		return http.StatusForbidden, "forbidden", "this operation is not permitted", true
	case errors.Is(err, domain.ErrDeadlinePassed):
		return http.StatusConflict, "deadline-passed", "the application deadline has passed", true
	case errors.Is(err, dirapp.ErrImportTooLarge):
		return http.StatusBadRequest, "import-too-large", "import is limited to 10,000 rows", true
	case errors.Is(err, dirapp.ErrImportEncoding):
		return http.StatusBadRequest, "import-encoding", "cannot read the character encoding (use UTF-8 or Shift_JIS)", true
	case errors.Is(err, dirapp.ErrImportFormat):
		return http.StatusBadRequest, "import-format", "CSV format does not match the roster", true
	case errors.Is(err, domain.ErrHeadcountInvalid):
		return http.StatusBadRequest, "invalid-headcount", "invalid headcount rule", true
	case errors.Is(err, domain.ErrDocumentsPending):
		return http.StatusConflict, "documents-pending", "required documents are not approved yet", true
	case errors.Is(err, domain.ErrFiscalYearInvalid):
		return http.StatusBadRequest, "invalid-fiscal-year", "the fiscal year values are not valid", true
	case errors.Is(err, domain.ErrFiscalYearExists):
		return http.StatusConflict, "fiscal-year-exists", "a fiscal year with this number already exists", true
	}
	return 0, "", "", false
}

func (h *DirectoryHandler) GetHeadcountRules(ctx context.Context, req api.GetHeadcountRulesRequestObject) (api.GetHeadcountRulesResponseObject, error) {
	rules, err := h.Svc.HeadcountRulesOf(ctx, req.Id, domain.Kind(req.Kind))
	if err != nil {
		return nil, err
	}
	out := make(api.GetHeadcountRules200JSONResponse, 0, len(rules))
	for _, r := range rules {
		out = append(out, api.HeadcountRule{Role: api.HeadcountRuleRole(r.Role), Min: r.Min, Max: r.Max})
	}
	return out, nil
}

func (h *DirectoryHandler) SetHeadcountRules(ctx context.Context, req api.SetHeadcountRulesRequestObject) (api.SetHeadcountRulesResponseObject, error) {
	var rules []domain.HeadcountRule
	if req.Body != nil {
		for _, r := range *req.Body {
			rules = append(rules, domain.HeadcountRule{Role: domain.Role(r.Role), Min: r.Min, Max: r.Max})
		}
	}
	if err := h.Svc.SetHeadcountRules(ctx, req.Id, domain.Kind(req.Kind), rules); err != nil {
		return nil, err
	}
	return api.SetHeadcountRules204Response{}, nil
}

func (h *DirectoryHandler) CopyParticipation(ctx context.Context, req api.CopyParticipationRequestObject) (api.CopyParticipationResponseObject, error) {
	id, err := h.Svc.CopyParticipation(ctx, req.Id, req.Body.FiscalYearId)
	if err != nil {
		return nil, err
	}
	return api.CopyParticipation201JSONResponse{Id: id}, nil
}

func (h *DirectoryHandler) SearchPeople(ctx context.Context, req api.SearchPeopleRequestObject) (api.SearchPeopleResponseObject, error) {
	limit := 50
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
	}
	by := port.PrincipalFrom(ctx)
	hits, err := h.Svc.SearchPeople(ctx, req.Params.Q, limit, by.IsAdmin)
	if err != nil {
		return nil, err
	}
	out := make(api.SearchPeople200JSONResponse, 0, len(hits))
	for _, p := range hits {
		ph := api.PersonHit{Id: p.ID, DisplayName: p.DisplayName, Email: p.Email, Affiliation: api.PersonHitAffiliation(p.Affiliation)}
		if p.StudentNo != "" {
			no := p.StudentNo
			ph.StudentNo = &no
		}
		out = append(out, ph)
	}
	return out, nil
}

func (h *DirectoryHandler) GrantRuleException(ctx context.Context, req api.GrantRuleExceptionRequestObject) (api.GrantRuleExceptionResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("directory: not authenticated")
	}
	if err := h.Svc.GrantRuleException(ctx, by.PersonID, req.Id, req.Body.Rule, req.Body.Reason); err != nil {
		return nil, err
	}
	return api.GrantRuleException204Response{}, nil
}

// ListPersonRuleExceptions は年度の人のルールの例外（管理者。10-FR-45・49）。
func (h *DirectoryHandler) ListPersonRuleExceptions(ctx context.Context, req api.ListPersonRuleExceptionsRequestObject) (api.ListPersonRuleExceptionsResponseObject, error) {
	list, err := h.Svc.PersonRuleExceptionsOf(ctx, uuid.UUID(req.Id))
	if err != nil {
		return nil, err
	}
	out := make(api.ListPersonRuleExceptions200JSONResponse, 0, len(list))
	for _, e := range list {
		out = append(out, personRuleExceptionJSON(e))
	}
	return out, nil
}

// GrantPersonRuleException は教員の担当の兼任を理由つきで認める（管理者。10-FR-45・49）。
func (h *DirectoryHandler) GrantPersonRuleException(ctx context.Context, req api.GrantPersonRuleExceptionRequestObject) (api.GrantPersonRuleExceptionResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("directory: not authenticated")
	}
	e, err := h.Svc.GrantPersonRuleException(ctx, by.PersonID, uuid.UUID(req.Id), uuid.UUID(req.Body.PersonId), string(req.Body.Rule), req.Body.Reason)
	if err != nil {
		return nil, err
	}
	h.record(ctx, by, "rule-exception.grant", e)
	return api.GrantPersonRuleException201JSONResponse{Id: e.ID}, nil
}

// RevokePersonRuleException は例外を取り消す（管理者。10-FR-49）。
func (h *DirectoryHandler) RevokePersonRuleException(ctx context.Context, req api.RevokePersonRuleExceptionRequestObject) (api.RevokePersonRuleExceptionResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("directory: not authenticated")
	}
	e, err := h.Svc.RevokePersonRuleException(ctx, uuid.UUID(req.Id))
	if err != nil {
		return nil, err
	}
	h.record(ctx, by, "rule-exception.revoke", e)
	return api.RevokePersonRuleException204Response{}, nil
}

// record は例外の付与・取り消しを操作履歴に残す。決まった後の記録なので、失敗はログに残すだけにする。
func (h *DirectoryHandler) record(ctx context.Context, by *port.Principal, action string, e dirapp.PersonRuleException) {
	if h.Audit == nil {
		return
	}
	ev := auditport.Event{
		ActorPersonID:  by.PersonID,
		ActorSessionID: by.SessionID,
		Action:         action,
		ResourceKind:   "person_rule_exception",
		ResourceID:     e.ID.String(),
		Result:         "success",
		RequestID:      httpx.RequestID(ctx),
		Changes:        map[string]any{"fiscalYearId": e.FiscalYearID.String(), "rule": e.Rule, "personId": e.PersonID.String()},
	}
	if err := h.Audit.Record(ctx, ev); err != nil && h.Log != nil {
		h.Log.ErrorContext(ctx, "例外の操作を操作履歴に記録できませんでした", "err", err)
	}
}

func personRuleExceptionJSON(e dirapp.PersonRuleException) api.PersonRuleException {
	name := e.DisplayName
	return api.PersonRuleException{Id: e.ID, FiscalYearId: e.FiscalYearID, Rule: e.Rule, PersonId: e.PersonID, DisplayName: &name, Reason: e.Reason,
		GrantedBy: e.GrantedBy, GrantedAt: e.GrantedAt, RevokedAt: e.RevokedAt}
}

func (h *DirectoryHandler) RemoveParticipationMembership(ctx context.Context, req api.RemoveParticipationMembershipRequestObject) (api.RemoveParticipationMembershipResponseObject, error) {
	if err := h.Svc.RemoveMembership(ctx, port.PrincipalFrom(ctx).IsAdmin, req.Id, req.MembershipId); err != nil {
		return nil, err
	}
	return api.RemoveParticipationMembership204Response{}, nil
}

// LeaveParticipationMembership は、自分の所属から抜ける（構成員。10-FR-53）。
func (h *DirectoryHandler) LeaveParticipationMembership(ctx context.Context, req api.LeaveParticipationMembershipRequestObject) (api.LeaveParticipationMembershipResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if err := h.Svc.LeaveMembership(ctx, by.IsAdmin, by.PersonID, req.Id, req.MembershipId); err != nil {
		return nil, err
	}
	return api.LeaveParticipationMembership204Response{}, nil
}

func (h *DirectoryHandler) ChangeMembershipRole(ctx context.Context, req api.ChangeMembershipRoleRequestObject) (api.ChangeMembershipRoleResponseObject, error) {
	if err := h.Svc.ChangeMembershipRole(ctx, port.PrincipalFrom(ctx).IsAdmin, req.Id, req.MembershipId, domain.Role(req.Body.Role)); err != nil {
		return nil, err
	}
	return api.ChangeMembershipRole204Response{}, nil
}

func (h *DirectoryHandler) GetOrganizationRoster(ctx context.Context, req api.GetOrganizationRosterRequestObject) (api.GetOrganizationRosterResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("directory: not authenticated")
	}
	rows, err := h.Svc.RosterFor(ctx, by.PersonID, by.IsAdmin, req.Id, req.Params.Edition)
	if err != nil {
		return nil, err
	}
	out := make(api.GetOrganizationRoster200JSONResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, api.RosterRow{
			ParticipationId: r.ParticipationID, ParticipationName: r.ParticipationName, Kind: api.RosterRowKind(r.Kind),
			PersonId: r.PersonID, DisplayName: r.DisplayName, Email: r.Email, Role: api.RosterRowRole(r.Role),
		})
	}
	return out, nil
}

func (h *DirectoryHandler) GetOrganizationRosterCsv(ctx context.Context, req api.GetOrganizationRosterCsvRequestObject) (api.GetOrganizationRosterCsvResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("directory: not authenticated")
	}
	rows, err := h.Svc.RosterFor(ctx, by.PersonID, by.IsAdmin, req.Id, req.Params.Edition)
	if err != nil {
		return nil, err
	}
	body, err := dirapp.RosterCSV(rows)
	if err != nil {
		return nil, err
	}
	return api.GetOrganizationRosterCsv200TextcsvResponse{Body: bytes.NewReader(body), ContentLength: int64(len(body))}, nil
}

func (h *DirectoryHandler) ListMembershipRequests(ctx context.Context, req api.ListMembershipRequestsRequestObject) (api.ListMembershipRequestsResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("directory: not authenticated")
	}
	list, err := h.Svc.ListMembershipRequests(ctx, by.PersonID, by.IsAdmin, req.Id)
	if err != nil {
		return nil, err
	}
	out := make(api.ListMembershipRequests200JSONResponse, 0, len(list))
	for _, r := range list {
		out = append(out, api.MembershipRequest{Id: r.ID, PersonId: r.PersonID, DisplayName: r.DisplayName, Email: r.Email, RequestedAt: r.RequestedAt})
	}
	return out, nil
}

func (h *DirectoryHandler) ApproveMembershipRequest(ctx context.Context, req api.ApproveMembershipRequestRequestObject) (api.ApproveMembershipRequestResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("directory: not authenticated")
	}
	id, err := h.Svc.ApproveMembershipRequest(ctx, by.PersonID, by.IsAdmin, req.Id, req.RequestId, domain.Role(req.Body.Role))
	if err != nil {
		return nil, err
	}
	return api.ApproveMembershipRequest201JSONResponse{Id: id}, nil
}

func (h *DirectoryHandler) RejectMembershipRequest(ctx context.Context, req api.RejectMembershipRequestRequestObject) (api.RejectMembershipRequestResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("directory: not authenticated")
	}
	if err := h.Svc.RejectMembershipRequest(ctx, by.PersonID, by.IsAdmin, req.Id, req.RequestId); err != nil {
		return nil, err
	}
	return api.RejectMembershipRequest204Response{}, nil
}

func (h *DirectoryHandler) PreviewRosterImport(ctx context.Context, req api.PreviewRosterImportRequestObject) (api.PreviewRosterImportResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("directory: not authenticated")
	}
	text, err := dirapp.DecodeImportCSV(req.Body.CsvBase64)
	if err != nil {
		return nil, err
	}
	rows, err := dirapp.ParseImportCSV(text)
	if err != nil {
		return nil, err
	}
	preview, err := h.Svc.PreviewImport(ctx, by.IsAdmin, req.Id, req.YearId, rows)
	if err != nil {
		return nil, err
	}
	out := make([]api.ImportPreviewRow, 0, len(preview))
	for _, p := range preview {
		out = append(out, api.ImportPreviewRow{Line: p.Line, Email: p.Email, Participation: p.Participation, Role: p.Role, Action: api.ImportPreviewRowAction(p.Action), Reason: p.Reason})
	}
	return api.PreviewRosterImport200JSONResponse{Rows: out}, nil
}

// ApplyRosterImport は取込を書き込む。書けなかったときは applied=false で、確認の行を返す。
func (h *DirectoryHandler) ApplyRosterImport(ctx context.Context, req api.ApplyRosterImportRequestObject) (api.ApplyRosterImportResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("directory: not authenticated")
	}
	text, err := dirapp.DecodeImportCSV(req.Body.CsvBase64)
	if err != nil {
		return nil, err
	}
	rows, err := dirapp.ParseImportCSV(text)
	if err != nil {
		return nil, err
	}
	preview, applied, err := h.Svc.ApplyImport(ctx, by.IsAdmin, req.Id, req.YearId, rows)
	if err != nil {
		return nil, err
	}
	out := make([]api.ImportPreviewRow, 0, len(preview))
	for _, p := range preview {
		out = append(out, api.ImportPreviewRow{Line: p.Line, Email: p.Email, Participation: p.Participation, Role: p.Role, Action: api.ImportPreviewRowAction(p.Action), Reason: p.Reason})
	}
	return api.ApplyRosterImport200JSONResponse{Applied: applied, Rows: out}, nil
}

// EnqueueRosterImport は取込を待ち行列に入れる（10-FR-61）。
func (h *DirectoryHandler) EnqueueRosterImport(ctx context.Context, req api.EnqueueRosterImportRequestObject) (api.EnqueueRosterImportResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("directory: not authenticated")
	}
	text, err := dirapp.DecodeImportCSV(req.Body.CsvBase64)
	if err != nil {
		return nil, err
	}
	id, err := h.Svc.EnqueueImport(ctx, by.PersonID, by.IsAdmin, req.Id, req.YearId, text)
	if err != nil {
		return nil, err
	}
	return api.EnqueueRosterImport202JSONResponse{JobId: id}, nil
}

// GetRosterImportJob は取込ジョブの状態と結果を返す。
func (h *DirectoryHandler) GetRosterImportJob(ctx context.Context, req api.GetRosterImportJobRequestObject) (api.GetRosterImportJobResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("directory: not authenticated")
	}
	j, err := h.Svc.ImportJobFor(ctx, by.PersonID, by.IsAdmin, req.JobId)
	if err != nil {
		return nil, err
	}
	out := api.RosterImportJob{JobId: j.ID, Status: api.RosterImportJobStatus(j.Status), Error: j.Error}
	if j.Result != nil {
		rows := make([]api.ImportPreviewRow, 0, len(j.Result))
		for _, p := range j.Result {
			rows = append(rows, api.ImportPreviewRow{Line: p.Line, Email: p.Email, Participation: p.Participation, Role: p.Role, Action: api.ImportPreviewRowAction(p.Action), Reason: p.Reason})
		}
		out.Rows = &rows
	}
	return api.GetRosterImportJob200JSONResponse(out), nil
}

// importWorker は取込の待ち行列を、一件ずつ処理し続ける（サーバーの内部のループ）。
func importWorker(svc *dirapp.Service, log *slog.Logger, interval time.Duration) func(context.Context) {
	return func(ctx context.Context) {
		for {
			did, err := svc.WorkImportQueue(ctx)
			if err != nil && ctx.Err() == nil {
				log.ErrorContext(ctx, "roster import: work", "err", err)
			}
			if did {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(interval):
			}
		}
	}
}

// SetApplicationDeadline は年度の応募の締切を決める（管理者）。
func (h *DirectoryHandler) SetApplicationDeadline(ctx context.Context, req api.SetApplicationDeadlineRequestObject) (api.SetApplicationDeadlineResponseObject, error) {
	if err := h.Svc.SetApplicationDeadline(ctx, req.Id, req.Body.Deadline); err != nil {
		return nil, err
	}
	return api.SetApplicationDeadline204Response{}, nil
}

// ListMyParticipations は自分の参加（所属か担当教員の参加）を返す（10-FR-01）。
func (h *DirectoryHandler) ListMyParticipations(ctx context.Context, req api.ListMyParticipationsRequestObject) (api.ListMyParticipationsResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("directory: not authenticated")
	}
	list, err := h.Svc.MyParticipations(ctx, by.PersonID)
	if err != nil {
		return nil, err
	}
	out := make(api.ListMyParticipations200JSONResponse, 0, len(list))
	for _, p := range list {
		ms := make([]api.MyMembership, 0, len(p.Memberships))
		for _, m := range p.Memberships {
			ms = append(ms, api.MyMembership{Id: m.ID, Role: api.MemberRole(m.Role)})
		}
		out = append(out, api.MyParticipation{
			Id: p.ID, Name: p.Name, Kind: api.MyParticipationKind(p.Kind), Status: api.MyParticipationStatus(p.Status),
			OrganizationId: p.OrganizationID, OrganizationName: p.OrganizationName,
			FiscalYearId: p.FiscalYearID, FiscalYearName: p.FiscalYearName, IsCurrent: p.IsCurrent,
			Memberships: ms, Advisor: p.Advisor,
		})
	}
	return out, nil
}

// CreateMyParticipation は、学生が団体と参加を自分で作り、自分を代表者にする（10-FR-79）。
func (h *DirectoryHandler) CreateMyParticipation(ctx context.Context, req api.CreateMyParticipationRequestObject) (api.CreateMyParticipationResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("directory: not authenticated")
	}
	kind := domain.Kind(req.Body.Kind)
	id, err := h.Svc.CreateMyParticipation(ctx, by.PersonID, dirapp.NewMyParticipation{
		Kind: kind, OrganizationKind: string(req.Body.OrganizationKind),
		OrganizationName: req.Body.OrganizationName, Name: req.Body.Name,
	})
	if err != nil {
		return nil, err
	}
	h.recordSelf(ctx, by, "participation.self_create", id, kind)
	return api.CreateMyParticipation201JSONResponse{Id: id}, nil
}

// GetMyGrade は本人の今の年度の学年を返す（10-FR-80）。
func (h *DirectoryHandler) GetMyGrade(ctx context.Context, _ api.GetMyGradeRequestObject) (api.GetMyGradeResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("directory: not authenticated")
	}
	g, err := h.Svc.MyGradeOf(ctx, by.PersonID)
	if err != nil {
		return nil, err
	}
	out := api.GetMyGrade200JSONResponse{CanRegister: g.CanRegister}
	if g.Grade != 0 {
		out.Grade = &g.Grade
	}
	return out, nil
}

// SetMyGrade は学生が自分の学年を登録する（10-FR-80）。
func (h *DirectoryHandler) SetMyGrade(ctx context.Context, req api.SetMyGradeRequestObject) (api.SetMyGradeResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("directory: not authenticated")
	}
	if err := h.Svc.SetMyGrade(ctx, by.PersonID, req.Body.Grade); err != nil {
		return nil, err
	}
	h.recordOwn(ctx, by, "person.grade_set", "person", by.PersonID, map[string]any{"grade": req.Body.Grade})
	return api.SetMyGrade204Response{}, nil
}

// DeleteMyParticipation は、代表者が自分の参加を消す（10-FR-79）。消したあとの記録には、種類だけを残す。
func (h *DirectoryHandler) DeleteMyParticipation(ctx context.Context, req api.DeleteMyParticipationRequestObject) (api.DeleteMyParticipationResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("directory: not authenticated")
	}
	p, err := h.Svc.Get(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	if err := h.Svc.DeleteMyParticipation(ctx, by.PersonID, req.Id); err != nil {
		return nil, err
	}
	h.recordSelf(ctx, by, "participation.self_delete", req.Id, p.Kind)
	return api.DeleteMyParticipation204Response{}, nil
}

// recordSelf は、自分で団体を作る・消す操作を操作履歴に残す。決まった後の記録なので、失敗はログに残すだけにする。
// 詳細には種類だけを入れ、人の名前は入れない。
func (h *DirectoryHandler) recordSelf(ctx context.Context, by *port.Principal, action string, id uuid.UUID, kind domain.Kind) {
	h.recordOwn(ctx, by, action, "participation", id, map[string]any{"kind": string(kind)})
}

// recordOwn は、本人が自分についてした操作を操作履歴に残す（失敗はログだけ）。
func (h *DirectoryHandler) recordOwn(ctx context.Context, by *port.Principal, action, resource string, id uuid.UUID, changes map[string]any) {
	if h.Audit == nil {
		return
	}
	ev := auditport.Event{
		ActorPersonID:  by.PersonID,
		ActorSessionID: by.SessionID,
		Action:         action,
		ResourceKind:   resource,
		ResourceID:     id.String(),
		Result:         "success",
		RequestID:      httpx.RequestID(ctx),
		Changes:        changes,
	}
	if err := h.Audit.Record(ctx, ev); err != nil && h.Log != nil {
		h.Log.ErrorContext(ctx, "団体の操作を操作履歴に記録できませんでした", "err", err)
	}
}

// ListParticipationMembers は参加の構成員（名簿）を返す。認可は membership:read（一般の構成員は 403。10-FR-76）。
func (h *DirectoryHandler) ListParticipationMembers(ctx context.Context, req api.ListParticipationMembersRequestObject) (api.ListParticipationMembersResponseObject, error) {
	list, err := h.Svc.ParticipationMembers(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	out := make(api.ListParticipationMembers200JSONResponse, 0, len(list))
	for _, m := range list {
		out = append(out, api.ParticipationMember{
			MembershipId: m.MembershipID, PersonId: m.PersonID, DisplayName: m.DisplayName, Email: m.Email,
			Role: api.MemberRole(m.Role),
		})
	}
	return out, nil
}

// ListParticipationAdvisorPeople は参加の担当教員の名前とメール（構成員の名簿を見られる人。10-FR-21）。
func (h *DirectoryHandler) ListParticipationAdvisorPeople(ctx context.Context, req api.ListParticipationAdvisorPeopleRequestObject) (api.ListParticipationAdvisorPeopleResponseObject, error) {
	list, err := h.Svc.AdvisorPeople(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	out := make(api.ListParticipationAdvisorPeople200JSONResponse, 0, len(list))
	for _, a := range list {
		out = append(out, api.AdvisorPerson{PersonId: a.PersonID, DisplayName: a.DisplayName, Email: a.Email})
	}
	return out, nil
}
