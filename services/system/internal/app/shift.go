package app

import (
	"context"
	"errors"
	"net/http"
	"regexp"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/outbox"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/libs/go/rp/web"
	"github.com/fumikun/hr/services/system/internal/api"
	"github.com/fumikun/hr/services/system/internal/identity/port"
	notifypg "github.com/fumikun/hr/services/system/internal/notify/adapter/out/pg"
	notifyapp "github.com/fumikun/hr/services/system/internal/notify/app"
	shiftpg "github.com/fumikun/hr/services/system/internal/shift/adapter/out/pg"
	shiftapp "github.com/fumikun/hr/services/system/internal/shift/app"
	"github.com/fumikun/hr/services/system/internal/shift/domain"
)

// ProvideShift は希望（シフト）の Provider（SPEC-16 段5。旧 Hono の availability・scope）。
func ProvideShift(r *tx.PgxRunner, rec auditport.Recorder, c clock.Clock, notify *notifyapp.Service) *shiftapp.Service {
	return &shiftapp.Service{Store: shiftpg.NewStore(r), Runner: r, Audit: rec, Clock: c,
		Reminder: notifyapp.ShiftRequestReminder{Svc: notify, People: notifypg.NewStore(r)}}
}

// ProvideShiftAssign は割り当て（自動割り当て・手動の編集・公開）の Provider（旧 Hono の assign）。
func ProvideShiftAssign(r *tx.PgxRunner, rec auditport.Recorder, c clock.Clock, ob outbox.Publisher, sv shiftapp.Solver) *shiftapp.AssignService {
	return &shiftapp.AssignService{Store: shiftpg.NewStore(r), Runner: r, Audit: rec, Clock: c, Outbox: ob, Solver: sv}
}

// ProvideShiftStructure は部門・課・班・持ち場・枠の設定（管理者）の Provider（旧 Hono の admin の routes）。
func ProvideShiftStructure(r *tx.PgxRunner, rec auditport.Recorder) *shiftapp.StructureService {
	return &shiftapp.StructureService{Store: shiftpg.NewStore(r), Runner: r, Audit: rec}
}

// ProvideShiftUsers は利用者・有効化・操作履歴・初回確認の Provider（旧 Hono の admin の users・activation・audit と、/api/me）。
func ProvideShiftUsers(r *tx.PgxRunner, rec auditport.Recorder, c clock.Clock) *shiftapp.UsersService {
	return &shiftapp.UsersService{Store: shiftpg.NewStore(r), Runner: r, Audit: rec, Clock: c}
}

// ShiftHandler は希望・受付期間・日程・受付設定・部門の設定の API。旧 URL は legacy_shift.go が書き換えて、ここに届ける。
// エラーの形は旧 Hono と同じ {error: ...}（403 の period_closed は rows も返す）。
type ShiftHandler struct {
	Svc       *shiftapp.Service
	Structure *shiftapp.StructureService
	Assign    *shiftapp.AssignService
	Users     *shiftapp.UsersService
}

// legacyUserID は要求した人の旧 users.id。ログイン中で、旧の人がいなければ ok=false。
func legacyUserID(ctx context.Context) (int, bool) {
	p := port.PrincipalFrom(ctx)
	if p == nil || p.LegacyID == nil {
		return 0, false
	}
	return int(*p.LegacyID), true
}

// unauthorizedLegacy は旧 Hono と同じ 401 を書く（旧の人がいない、ログインしていない）。
func unauthorizedLegacy(ctx context.Context) {
	if w, r := web.HTTPFrom(ctx); w != nil && r != nil {
		httpx.WriteProblem(w, r, http.StatusUnauthorized, "unauthorized", "please sign in", "")
	}
}

// shiftActor は操作している人（操作履歴用）。
func shiftActor(ctx context.Context) shiftapp.Actor {
	a := shiftapp.Actor{RequestID: httpx.RequestID(ctx)}
	if p := port.PrincipalFrom(ctx); p != nil {
		a.Person, a.Session = p.PersonID, p.SessionID
		if p.LegacyID != nil {
			a.LegacyID = int(*p.LegacyID)
		}
	}
	return a
}

var dayPattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// entriesOf は本文の希望を変換する。区分が合わなければ ok=false（旧 Hono の検証と同じく 400）。
func entriesOf(in []api.AvailabilityEntry) ([]domain.Entry, bool) {
	out := make([]domain.Entry, 0, len(in))
	for _, e := range in {
		typ := domain.Type(e.Type)
		if typ != domain.Want && typ != domain.OK && typ != domain.NG {
			return nil, false
		}
		out = append(out, domain.Entry{Type: typ, DepartmentID: e.DepartmentId, StartsAt: e.StartsAt, EndsAt: e.EndsAt})
	}
	return out, true
}

func periodDTO(p domain.Period) api.ShiftPeriod {
	return api.ShiftPeriod{OpensAt: p.OpensAt, ClosesAt: p.ClosesAt}
}

func periodOf(p api.ShiftPeriod) domain.Period {
	return domain.Period{OpensAt: p.OpensAt, ClosesAt: p.ClosesAt}
}

func availabilityViewDTO(v *shiftapp.View) api.AvailabilityView {
	out := api.AvailabilityView{
		Period: periodDTO(v.Period), Open: v.Open, Days: v.Days, SubmittedAt: v.SubmittedAt,
		Departments: make([]api.AvailabilityDepartment, 0, len(v.Departments)),
		Slots:       make([]api.AvailabilitySlot, 0, len(v.Slots)),
		Entries:     make([]api.AvailabilityEntry, 0, len(v.Entries)),
	}
	for _, d := range v.Departments {
		out.Departments = append(out.Departments, api.AvailabilityDepartment{
			Id: d.ID, Name: d.Name, Open: d.Open, OpensAt: d.OpensAt, ClosesAt: d.ClosesAt, Days: d.Days,
		})
	}
	for _, s := range v.Slots {
		out.Slots = append(out.Slots, api.AvailabilitySlot{DepartmentId: s.DepartmentID, StartsAt: s.StartsAt, EndsAt: s.EndsAt})
	}
	for _, e := range v.Entries {
		out.Entries = append(out.Entries, api.AvailabilityEntry{
			Type: api.AvailabilityEntryType(e.Type), DepartmentId: e.DepartmentID, StartsAt: e.StartsAt, EndsAt: e.EndsAt,
		})
	}
	return out
}

// entryErrorsDTO は入力の検証の失敗（どの行が、なぜ）。
func entryErrorsDTO(errs []domain.EntryError) api.ShiftEntryErrors {
	out := api.ShiftEntryErrors{Errors: []struct {
		Index  int    `json:"index"`
		Reason string `json:"reason"`
	}{}}
	for _, e := range errs {
		out.Errors = append(out.Errors, struct {
			Index  int    `json:"index"`
			Reason string `json:"reason"`
		}{Index: e.Index, Reason: e.Reason})
	}
	return out
}

func resolvedDTO(id int, deptID *int, r shiftapp.ResolvedView) api.ShiftScopeResolved {
	_ = id
	return api.ShiftScopeResolved{
		Id: r.ID, DepartmentId: deptID, OpensAt: r.Resolved.OpensAt, ClosesAt: r.Resolved.ClosesAt,
		Days: r.Resolved.Days, PeriodFrom: api.ShiftScopeResolvedPeriodFrom(r.Resolved.PeriodFrom),
		DaysFrom: api.ShiftScopeResolvedDaysFrom(r.Resolved.DaysFrom),
	}
}

func scopesDTO(v *shiftapp.ScopesView) api.ShiftScopes {
	out := api.ShiftScopes{
		EventDays: v.EventDays, EventDaysSaved: v.EventDaysSaved, Global: periodDTO(v.Global),
		Scopes:      []api.ShiftScopeSetting{},
		Departments: []api.ShiftScopeResolved{},
		Posts:       []api.ShiftScopeResolved{},
	}
	for _, s := range v.Scopes {
		var days *[]string
		if s.Days != nil {
			d := s.Days
			days = &d
		}
		out.Scopes = append(out.Scopes, api.ShiftScopeSetting{
			Type: api.ShiftScopeSettingType(s.Type), Id: s.ID, OpensAt: s.OpensAt, ClosesAt: s.ClosesAt, Days: days,
		})
	}
	for _, d := range v.Departments {
		out.Departments = append(out.Departments, resolvedDTO(d.ID, nil, d))
	}
	for _, p := range v.Posts {
		out.Posts = append(out.Posts, resolvedDTO(p.ID, p.DepartmentID, p))
	}
	return out
}

func (h *ShiftHandler) GetMyAvailability(ctx context.Context, _ api.GetMyAvailabilityRequestObject) (api.GetMyAvailabilityResponseObject, error) {
	uid, ok := legacyUserID(ctx)
	if !ok {
		unauthorizedLegacy(ctx)
		return nil, nil
	}
	v, err := h.Svc.MyView(ctx, uid)
	if err != nil {
		return nil, err
	}
	return api.GetMyAvailability200JSONResponse(availabilityViewDTO(v)), nil
}

func (h *ShiftHandler) SaveMyAvailability(ctx context.Context, req api.SaveMyAvailabilityRequestObject) (api.SaveMyAvailabilityResponseObject, error) {
	uid, ok := legacyUserID(ctx)
	if !ok {
		unauthorizedLegacy(ctx)
		return nil, nil
	}
	entries, ok := entriesOf(req.Body.Entries)
	if !ok {
		return api.SaveMyAvailability400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	var closed *domain.PeriodClosedError
	var bad *domain.EntryErrors
	err := h.Svc.SaveMyAvailability(ctx, shiftActor(ctx), uid, entries)
	switch {
	case err == nil:
		return api.SaveMyAvailability200JSONResponse{Ok: true}, nil
	case errors.As(err, &closed):
		return api.SaveMyAvailability403JSONResponse{Error: "period_closed", Rows: closed.Rows}, nil
	case errors.As(err, &bad):
		return api.SaveMyAvailability422JSONResponse(entryErrorsDTO(bad.Errors)), nil
	case errors.Is(err, domain.ErrNotFound):
		return api.SaveMyAvailability404JSONResponse{Error: "not_found"}, nil
	}
	return nil, err
}

func (h *ShiftHandler) GetAvailabilityPeriod(ctx context.Context, _ api.GetAvailabilityPeriodRequestObject) (api.GetAvailabilityPeriodResponseObject, error) {
	p, err := h.Svc.AvailabilityPeriod(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetAvailabilityPeriod200JSONResponse(periodDTO(p)), nil
}

func (h *ShiftHandler) SetAvailabilityPeriod(ctx context.Context, req api.SetAvailabilityPeriodRequestObject) (api.SetAvailabilityPeriodResponseObject, error) {
	if req.Body == nil {
		return api.SetAvailabilityPeriod400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	p := periodOf(*req.Body)
	err := h.Svc.SetAvailabilityPeriod(ctx, shiftActor(ctx), p)
	switch {
	case err == nil:
		return api.SetAvailabilityPeriod200JSONResponse(periodDTO(p)), nil
	case errors.Is(err, domain.ErrInvalid):
		return api.SetAvailabilityPeriod400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	return nil, err
}

func (h *ShiftHandler) GetAvailabilityStatus(ctx context.Context, _ api.GetAvailabilityStatusRequestObject) (api.GetAvailabilityStatusResponseObject, error) {
	rows, err := h.Svc.InputStatus(ctx)
	if err != nil {
		return nil, err
	}
	out := api.GetAvailabilityStatus200JSONResponse{}
	for _, r := range rows {
		out = append(out, api.ShiftInputStatus{
			UserId: r.UserID, Name: r.Name, Email: r.Email, Required: r.Required,
			SubmittedAt: r.SubmittedAt, EntryCount: r.EntryCount,
		})
	}
	return out, nil
}

func (h *ShiftHandler) RemindAvailability(ctx context.Context, req api.RemindAvailabilityRequestObject) (api.RemindAvailabilityResponseObject, error) {
	var department *int
	if req.Body != nil {
		department = req.Body.DepartmentId
	}
	sent, err := h.Svc.Remind(ctx, shiftActor(ctx), department)
	if err != nil {
		return nil, err
	}
	return api.RemindAvailability200JSONResponse{Sent: sent}, nil
}

func (h *ShiftHandler) GetUserAvailability(ctx context.Context, req api.GetUserAvailabilityRequestObject) (api.GetUserAvailabilityResponseObject, error) {
	if req.Id < 1 {
		return api.GetUserAvailability404JSONResponse{LegacyErrorJSONResponse: legacyErr("not_found")}, nil
	}
	v, err := h.Svc.UserView(ctx, req.Id)
	switch {
	case err == nil:
		return api.GetUserAvailability200JSONResponse(availabilityViewDTO(v)), nil
	case errors.Is(err, domain.ErrNotFound):
		return api.GetUserAvailability404JSONResponse{LegacyErrorJSONResponse: legacyErr("not_found")}, nil
	}
	return nil, err
}

func (h *ShiftHandler) SaveUserAvailability(ctx context.Context, req api.SaveUserAvailabilityRequestObject) (api.SaveUserAvailabilityResponseObject, error) {
	if req.Id < 1 {
		return api.SaveUserAvailability404JSONResponse{Error: "not_found"}, nil
	}
	entries, ok := entriesOf(req.Body.Entries)
	if !ok {
		return api.SaveUserAvailability400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	var bad *domain.EntryErrors
	err := h.Svc.SaveUserAvailability(ctx, shiftActor(ctx), req.Id, entries)
	switch {
	case err == nil:
		return api.SaveUserAvailability200JSONResponse{Ok: true}, nil
	case errors.As(err, &bad):
		return api.SaveUserAvailability422JSONResponse(entryErrorsDTO(bad.Errors)), nil
	case errors.Is(err, domain.ErrNotFound):
		return api.SaveUserAvailability404JSONResponse{Error: "not_found"}, nil
	}
	return nil, err
}

func (h *ShiftHandler) GetScopes(ctx context.Context, _ api.GetScopesRequestObject) (api.GetScopesResponseObject, error) {
	v, err := h.Svc.Scopes(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetScopes200JSONResponse(scopesDTO(v)), nil
}

func (h *ShiftHandler) SetEventDays(ctx context.Context, req api.SetEventDaysRequestObject) (api.SetEventDaysResponseObject, error) {
	if req.Body == nil || !validDays(req.Body.Days, 1, 14) {
		return api.SetEventDays400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	days, err := h.Svc.SetEventDays(ctx, shiftActor(ctx), req.Body.Days)
	if err != nil {
		return nil, err
	}
	return api.SetEventDays200JSONResponse{Days: days}, nil
}

func (h *ShiftHandler) SetScope(ctx context.Context, req api.SetScopeRequestObject) (api.SetScopeResponseObject, error) {
	notFound := api.SetScope404JSONResponse{Error: "not_found"}
	if req.Id < 1 || (req.Type != string(domain.ScopeDepartment) && req.Type != string(domain.ScopePost)) {
		return notFound, nil
	}
	b := req.Body
	if b == nil || (b.OpensAt == nil) != (b.ClosesAt == nil) ||
		(b.OpensAt != nil && !b.ClosesAt.After(*b.OpensAt)) {
		return api.SetScope400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	var days []string
	if b.Days != nil {
		if len(*b.Days) == 0 || !validDays(*b.Days, 1, 1<<30) {
			return api.SetScope400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
		}
		days = *b.Days
	}
	err := h.Svc.SetScope(ctx, shiftActor(ctx), domain.ScopeSetting{
		Type: domain.ScopeType(req.Type), ID: req.Id, OpensAt: b.OpensAt, ClosesAt: b.ClosesAt, Days: days,
	})
	switch {
	case err == nil:
		return api.SetScope200JSONResponse{Ok: true}, nil
	case errors.Is(err, domain.ErrNotFound):
		return notFound, nil
	case errors.Is(err, domain.ErrDayNotInEvent):
		return api.SetScope400JSONResponse{LegacyErrorJSONResponse: legacyErr("day_not_in_event")}, nil
	}
	return nil, err
}

// validDays は日付の並び（YYYY-MM-DD、重なりなし、件数の範囲）を確かめる。
func validDays(days []string, minN, maxN int) bool {
	if len(days) < minN || len(days) > maxN {
		return false
	}
	seen := map[string]bool{}
	for _, d := range days {
		if !dayPattern.MatchString(d) || seen[d] {
			return false
		}
		seen[d] = true
	}
	return true
}
