package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/rp/web"
	"github.com/fumikun/hr/services/system/internal/api"
	"github.com/fumikun/hr/services/system/internal/shift/adapter/out/highs"
	shiftapp "github.com/fumikun/hr/services/system/internal/shift/app"
	"github.com/fumikun/hr/services/system/internal/shift/domain"
)

// 割り当て（シフトの自動割り当て・手動の編集・公開）の API。旧 Hono の server/src/assign/routes.ts の写し（/audit は別）。
// 認可は管理者（x-authz: shift:admin）。初回確認が済んでいない人は 403 onboarding_required（旧 requireConfirmed）。
// 応答の形・状態コード・error の値は旧と同じにする。時刻はミリ秒つき UTC の ISO（domain.IsoMillis）。

// ProvideAssignSolver は割り当てのソルバー（HiGHS を子プロセスで呼ぶ）。HIGHS_PATH が空なら、実行は failed になる。
func ProvideAssignSolver(cfg *config.Config) shiftapp.Solver {
	return &highs.Solver{Path: cfg.HighsPath}
}

// writeLegacyJSON は旧 Hono と同じ {"error": "..."} の応答を直接書く（生成した応答の型に当てはまらないとき）。
func writeLegacyJSON(ctx context.Context, status int, code string) {
	if w, r := web.HTTPFrom(ctx); w != nil && r != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
	}
}

// assignGate は割り当ての API の入口の確かめ（adminGate と同じ）。通れば操作の主体を返す。
// 通れないときは応答を書いてあるので、呼び出し元は nil を返す。
func (h *ShiftHandler) assignGate(ctx context.Context) (shiftapp.Actor, bool, error) {
	gate, err := h.adminGate(ctx)
	if err != nil {
		return shiftapp.Actor{}, false, err
	}
	switch gate {
	case gateUnauthorized:
		unauthorizedLegacy(ctx)
		return shiftapp.Actor{}, false, nil
	case gateOnboarding:
		writeLegacyJSON(ctx, http.StatusForbidden, "onboarding_required")
		return shiftapp.Actor{}, false, nil
	}
	return shiftActor(ctx), true, nil
}

// assignPair は URL の人と枠の ID（数字でなければ ok=false。旧の経路に合わず 404）。
func assignPair(userID, slotID string) (domain.Pair, bool) {
	u, ok1 := shiftID(userID)
	s, ok2 := shiftID(slotID)
	return domain.Pair{UserID: u, SlotID: s}, ok1 && ok2
}

// --- 応答の形 ---

func assignmentDTO(a domain.Assignment) api.AssignAssignment {
	return api.AssignAssignment{UserId: a.UserID, SlotId: a.SlotID, Source: api.AssignAssignmentSource(a.Source),
		Locked: a.Locked, Status: api.AssignAssignmentStatus(a.Status)}
}

func assignmentsDTO(as []domain.Assignment) []api.AssignAssignment {
	out := make([]api.AssignAssignment, 0, len(as))
	for _, a := range as {
		out = append(out, assignmentDTO(a))
	}
	return out
}

func publishedDTO(p domain.PublishedShift) api.AssignPublished {
	return api.AssignPublished{UserId: p.UserID, SlotId: p.SlotID, DepartmentId: p.DepartmentID, PostId: p.PostID,
		Post: p.Post, StartsAt: domain.IsoMillis(p.StartsAt), EndsAt: domain.IsoMillis(p.EndsAt)}
}

func publishedsDTO(ps []domain.PublishedShift) []api.AssignPublished {
	out := make([]api.AssignPublished, 0, len(ps))
	for _, p := range ps {
		out = append(out, publishedDTO(p))
	}
	return out
}

func violationsDTO(vs []domain.Violation) []api.AssignViolation {
	out := make([]api.AssignViolation, 0, len(vs))
	for _, v := range vs {
		out = append(out, api.AssignViolation{UserId: v.UserID, SlotId: v.SlotID, Reason: api.AssignViolationReason(v.Reason)})
	}
	return out
}

func pairsDTO(ps []domain.Pair) []api.AssignPair {
	out := make([]api.AssignPair, 0, len(ps))
	for _, p := range ps {
		out = append(out, api.AssignPair{UserId: p.UserID, SlotId: p.SlotID})
	}
	return out
}

func assignRunDTO(r domain.Run) api.AssignRun {
	out := api.AssignRun{
		Id: r.ID, Status: api.AssignRunStatus(r.Status), Phase: r.Phase,
		StartedAt: domain.IsoMillis(r.StartedAt), DepartmentId: r.DepartmentID, Error: r.Error,
	}
	if r.FinishedAt != nil {
		s := domain.IsoMillis(*r.FinishedAt)
		out.FinishedAt = &s
	}
	if r.Result != nil {
		sum := api.AssignRunSummary{DepartmentId: r.Result.DepartmentID, Assigned: r.Result.Assigned,
			Removed: r.Result.Removed, ShortageSlots: r.Result.ShortageSlots, ShortagePeople: r.Result.ShortagePeople,
			SolverStatus: r.Result.SolverStatus, BalanceHours: r.Result.BalanceHours, Mode: r.Result.Mode}
		out.Result = &sum
	}
	if r.Proposal != nil {
		out.Proposal = &api.AssignProposal{Version: r.Proposal.Version,
			Add: pairsDTO(r.Proposal.Add), Remove: pairsDTO(r.Proposal.Remove)}
	}
	return out
}

// assignRunNull は最後の実行がないときの応答（null）。
type assignRunNull struct{}

func (assignRunNull) VisitGetAssignRunResponse(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, err := w.Write([]byte("null"))
	return err
}

// assignError は割り当てのエラーを、旧と同じ状態コードと error の値にする（対応のないものは ok=false）。
func assignError(err error) (status int, code string, ok bool) {
	switch {
	case errors.Is(err, shiftapp.ErrAssignStale):
		return http.StatusPreconditionFailed, "stale", true
	case errors.Is(err, shiftapp.ErrUnknownUser):
		return http.StatusBadRequest, "unknown_user", true
	case errors.Is(err, shiftapp.ErrUnknownSlot):
		return http.StatusBadRequest, "unknown_slot", true
	case errors.Is(err, domain.ErrUnknownDepartment):
		return http.StatusBadRequest, "unknown_department", true
	case errors.Is(err, shiftapp.ErrDoubleBooked):
		return http.StatusConflict, "double_booked", true
	case errors.Is(err, shiftapp.ErrAssignExists):
		return http.StatusConflict, "exists", true
	case errors.Is(err, shiftapp.ErrRunAlreadyActive):
		return http.StatusConflict, "already_running", true
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound, "not_found", true
	}
	return 0, "", false
}

// --- 実行 ---

func (h *ShiftHandler) GetAssignRun(ctx context.Context, req api.GetAssignRunRequestObject) (api.GetAssignRunResponseObject, error) {
	if _, ok, err := h.assignGate(ctx); err != nil || !ok {
		return nil, err
	}
	var dept *int
	if req.Params.DepartmentId != nil && *req.Params.DepartmentId != "" {
		n, err := strconv.Atoi(*req.Params.DepartmentId)
		if err != nil {
			return api.GetAssignRun400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
		}
		dept = &n
	}
	r, err := h.Assign.LatestRunOf(ctx, dept)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return assignRunNull{}, nil
	}
	return api.GetAssignRun200JSONResponse(assignRunDTO(*r)), nil
}

func (h *ShiftHandler) StartAssignRun(ctx context.Context, req api.StartAssignRunRequestObject) (api.StartAssignRunResponseObject, error) {
	actor, ok, err := h.assignGate(ctx)
	if err != nil || !ok {
		return nil, err
	}
	b := req.Body
	if b == nil {
		return api.StartAssignRun400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	o := domain.RunOptions{TimeLimitSeconds: domain.DefaultTimeLimitSeconds, DepartmentID: b.DepartmentId,
		Mode: domain.RunModeFill}
	if b.TimeLimitSeconds != nil {
		o.TimeLimitSeconds = *b.TimeLimitSeconds
	}
	if o.TimeLimitSeconds < domain.MinTimeLimitSeconds || o.TimeLimitSeconds > domain.MaxTimeLimitSeconds {
		return api.StartAssignRun400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	if b.BalanceHours != nil {
		o.BalanceHours = *b.BalanceHours
	}
	if b.Mode != nil {
		o.Mode = string(*b.Mode)
		if o.Mode != domain.RunModeFill && o.Mode != domain.RunModeRebuild {
			return api.StartAssignRun400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
		}
	}
	exists, err := h.Assign.DepartmentExists(ctx, o.DepartmentID)
	if err != nil {
		return nil, err
	}
	if !exists {
		return api.StartAssignRun400JSONResponse{LegacyErrorJSONResponse: legacyErr("unknown_department")}, nil
	}
	run, err := h.Assign.Start(ctx, actor, o)
	switch {
	case err == nil:
		return api.StartAssignRun202JSONResponse(assignRunDTO(run)), nil
	case errors.Is(err, shiftapp.ErrRunAlreadyActive):
		return api.StartAssignRun409JSONResponse{Error: "already_running"}, nil
	}
	return nil, err
}

func (h *ShiftHandler) ApplyAssignRun(ctx context.Context, req api.ApplyAssignRunRequestObject) (api.ApplyAssignRunResponseObject, error) {
	actor, ok, err := h.assignGate(ctx)
	if err != nil || !ok {
		return nil, err
	}
	id, ok := shiftID(req.Id)
	if !ok {
		return api.ApplyAssignRun404JSONResponse{LegacyErrorJSONResponse: legacyErr("not_found")}, nil
	}
	out, err := h.Assign.Apply(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	switch out {
	case shiftapp.ApplyOK:
		return api.ApplyAssignRun200JSONResponse{Ok: true}, nil
	case shiftapp.ApplyStale:
		return api.ApplyAssignRun409JSONResponse{Error: "proposal_stale"}, nil
	}
	return api.ApplyAssignRun404JSONResponse{LegacyErrorJSONResponse: legacyErr("not_found")}, nil
}

func (h *ShiftHandler) DiscardAssignRunProposal(ctx context.Context, req api.DiscardAssignRunProposalRequestObject) (api.DiscardAssignRunProposalResponseObject, error) {
	if _, ok, err := h.assignGate(ctx); err != nil || !ok {
		return nil, err
	}
	id, ok := shiftID(req.Id)
	if !ok {
		return api.DiscardAssignRunProposal404JSONResponse{LegacyErrorJSONResponse: legacyErr("not_found")}, nil
	}
	closed, err := h.Assign.Discard(ctx, id)
	if err != nil {
		return nil, err
	}
	if !closed {
		return api.DiscardAssignRunProposal404JSONResponse{LegacyErrorJSONResponse: legacyErr("not_found")}, nil
	}
	return api.DiscardAssignRunProposal200JSONResponse{Ok: true}, nil
}

// --- 公開 ---

func (h *ShiftHandler) ConfirmAssignDepartment(ctx context.Context, req api.ConfirmAssignDepartmentRequestObject) (api.ConfirmAssignDepartmentResponseObject, error) {
	actor, ok, err := h.assignGate(ctx)
	if err != nil || !ok {
		return nil, err
	}
	if req.Body == nil {
		return api.ConfirmAssignDepartment400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	n, err := h.Assign.Confirm(ctx, actor, req.Body.DepartmentId, req.Params.IfMatch)
	if err != nil {
		if status, code, ok := assignError(err); ok {
			return confirmErr(status, code)
		}
		return nil, err
	}
	return api.ConfirmAssignDepartment200JSONResponse{Changed: n}, nil
}

// confirmErr は公開の応答のエラー（400 または 412）。
func confirmErr(status int, code string) (api.ConfirmAssignDepartmentResponseObject, error) {
	if status == http.StatusPreconditionFailed {
		return api.ConfirmAssignDepartment412JSONResponse{Error: code}, nil
	}
	return api.ConfirmAssignDepartment400JSONResponse{LegacyErrorJSONResponse: legacyErr(code)}, nil
}

func (h *ShiftHandler) UnconfirmAssignDepartment(ctx context.Context, req api.UnconfirmAssignDepartmentRequestObject) (api.UnconfirmAssignDepartmentResponseObject, error) {
	actor, ok, err := h.assignGate(ctx)
	if err != nil || !ok {
		return nil, err
	}
	if req.Body == nil {
		return api.UnconfirmAssignDepartment400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	n, err := h.Assign.Unconfirm(ctx, actor, req.Body.DepartmentId)
	if err != nil {
		if _, code, ok := assignError(err); ok {
			return api.UnconfirmAssignDepartment400JSONResponse{LegacyErrorJSONResponse: legacyErr(code)}, nil
		}
		return nil, err
	}
	return api.UnconfirmAssignDepartment200JSONResponse{Changed: n}, nil
}

// --- 読み ---

func (h *ShiftHandler) GetAssignState(ctx context.Context, _ api.GetAssignStateRequestObject) (api.GetAssignStateResponseObject, error) {
	if _, ok, err := h.assignGate(ctx); err != nil || !ok {
		return nil, err
	}
	st, err := h.Assign.State(ctx)
	if err != nil {
		return nil, err
	}
	shortages := make([]api.AssignShortage, 0, len(st.Shortages))
	for _, s := range st.Shortages {
		shortages = append(shortages, api.AssignShortage{SlotId: s.SlotID, Missing: s.Missing})
	}
	return api.GetAssignState200JSONResponse{
		Assignments:     assignmentsDTO(st.Assignments),
		Published:       publishedsDTO(st.Published),
		ExcludedSlotIds: intsOf(st.ExcludedSlots),
		Shortages:       shortages,
		Violations:      violationsDTO(st.Violations),
	}, nil
}

func (h *ShiftHandler) GetAssignBoard(ctx context.Context, _ api.GetAssignBoardRequestObject) (api.GetAssignBoardResponseObject, error) {
	if _, ok, err := h.assignGate(ctx); err != nil || !ok {
		return nil, err
	}
	b, err := h.Assign.Board(ctx)
	if err != nil {
		return nil, err
	}
	unconfirmed := make([]struct {
		DepartmentId int `json:"departmentId"`
		UserId       int `json:"userId"`
	}, 0, len(b.Unconfirmed))
	for _, u := range b.Unconfirmed {
		unconfirmed = append(unconfirmed, struct {
			DepartmentId int `json:"departmentId"`
			UserId       int `json:"userId"`
		}{u.DepartmentID, u.UserID})
	}
	avs := make([]struct {
		DepartmentId *int                              `json:"departmentId"`
		End          int                               `json:"end"`
		Start        int                               `json:"start"`
		Type         api.AssignBoardAvailabilitiesType `json:"type"`
		UserId       int                               `json:"userId"`
	}, 0, len(b.Availabilities))
	for _, a := range b.Availabilities {
		avs = append(avs, struct {
			DepartmentId *int                              `json:"departmentId"`
			End          int                               `json:"end"`
			Start        int                               `json:"start"`
			Type         api.AssignBoardAvailabilitiesType `json:"type"`
			UserId       int                               `json:"userId"`
		}{a.DepartmentID, int(a.End), int(a.Start), api.AssignBoardAvailabilitiesType(a.Type), a.UserID})
	}
	versions := make(map[string]string, len(b.Versions))
	for id, v := range b.Versions {
		versions[strconv.Itoa(id)] = v
	}
	return api.GetAssignBoard200JSONResponse{
		Assignments:     assignmentsDTO(b.Assignments),
		Published:       publishedsDTO(b.Published),
		Unconfirmed:     unconfirmed,
		ExcludedSlotIds: intsOf(b.ExcludedSlots),
		Availabilities:  avs,
		Versions:        versions,
	}, nil
}

func intsOf(xs []int) []int {
	if xs == nil {
		return []int{}
	}
	return xs
}

// --- 手動の編集 ---

func (h *ShiftHandler) AddAssignment(ctx context.Context, req api.AddAssignmentRequestObject) (api.AddAssignmentResponseObject, error) {
	actor, ok, err := h.assignGate(ctx)
	if err != nil || !ok {
		return nil, err
	}
	b := req.Body
	if b == nil {
		return api.AddAssignment400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	p := domain.Pair{UserID: b.UserId, SlotID: b.SlotId}
	res, err := h.Assign.Add(ctx, actor, p, b.FromSlotId, req.Params.IfMatch)
	if err != nil {
		if status, code, ok := assignError(err); ok {
			return addErr(status, code)
		}
		return nil, err
	}
	return api.AddAssignment201JSONResponse{Warnings: violationsDTO(res.Warnings), Version: res.Version}, nil
}

// addErr は手動の追加のエラーの応答。
func addErr(status int, code string) (api.AddAssignmentResponseObject, error) {
	switch status {
	case http.StatusPreconditionFailed:
		return api.AddAssignment412JSONResponse{Error: code}, nil
	case http.StatusConflict:
		return api.AddAssignment409JSONResponse{Error: code}, nil
	}
	return api.AddAssignment400JSONResponse{LegacyErrorJSONResponse: legacyErr(code)}, nil
}

func (h *ShiftHandler) RemoveAssignment(ctx context.Context, req api.RemoveAssignmentRequestObject) (api.RemoveAssignmentResponseObject, error) {
	actor, ok, err := h.assignGate(ctx)
	if err != nil || !ok {
		return nil, err
	}
	p, ok := assignPair(req.UserId, req.SlotId)
	if !ok {
		return api.RemoveAssignment404JSONResponse{LegacyErrorJSONResponse: legacyErr("not_found")}, nil
	}
	version, err := h.Assign.Remove(ctx, actor, p, req.Params.IfMatch)
	if err != nil {
		if status, code, ok := assignError(err); ok {
			if status == http.StatusPreconditionFailed {
				return api.RemoveAssignment412JSONResponse{Error: code}, nil
			}
			return api.RemoveAssignment404JSONResponse{LegacyErrorJSONResponse: legacyErr(code)}, nil
		}
		return nil, err
	}
	return api.RemoveAssignment200JSONResponse{Ok: true, Version: version}, nil
}

func (h *ShiftHandler) SetAssignmentLock(ctx context.Context, req api.SetAssignmentLockRequestObject) (api.SetAssignmentLockResponseObject, error) {
	actor, ok, err := h.assignGate(ctx)
	if err != nil || !ok {
		return nil, err
	}
	p, ok := assignPair(req.UserId, req.SlotId)
	if !ok {
		return api.SetAssignmentLock404JSONResponse{Error: "not_found"}, nil
	}
	if req.Body == nil || req.Body.Locked == nil {
		return api.SetAssignmentLock400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	if err := h.Assign.SetLocked(ctx, actor, p, *req.Body.Locked); err != nil {
		if _, code, ok := assignError(err); ok {
			return api.SetAssignmentLock404JSONResponse{Error: code}, nil
		}
		return nil, err
	}
	return api.SetAssignmentLock200JSONResponse{Ok: true}, nil
}
