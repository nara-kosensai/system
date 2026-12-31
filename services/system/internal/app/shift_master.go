package app

import (
	"context"
	"errors"
	"math"
	"strconv"
	"time"

	"github.com/fumikun/hr/services/system/internal/api"
	shiftapp "github.com/fumikun/hr/services/system/internal/shift/app"
	"github.com/fumikun/hr/services/system/internal/shift/domain"
)

// 部門・課・班・持ち場・枠（管理者）と、本人の確定済みシフト。旧 Hono の admin の routes.ts と assign/myShifts.ts の写し。
// 検査の順は旧 Hono と同じ（形の検査 → 部門などの存在 → 重なり）。ID は数字でなければ 404（旧 :id{[0-9]+} に合わない）。

// shiftID は URL の ID を読む。数字でなければ ok=false（旧 Hono では経路に合わず 404）。
func shiftID(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

// positiveQuery は任意の ID（正の整数）の問い合わせ。空や省略は nil（全部）。正の整数でなければ ok=false（旧 Hono の 400）。
func positiveQuery(raw *string) (p *int, ok bool) {
	if raw == nil || *raw == "" {
		return nil, true
	}
	n, valid := shiftID(*raw)
	if !valid || n == 0 {
		return nil, false
	}
	return &n, true
}

// nameOf は名前の入力を検める（前後の空白を除いて 1〜50 文字）。
func nameOf(b *api.ShiftNameRequest) (string, bool) {
	if b == nil || b.Name == nil {
		return "", false
	}
	return domain.ValidName(*b.Name)
}

// postInputOf は持ち場の入力を検めて整える（旧 postBody）。合同の部門は省略なら空。
func postInputOf(b *api.ShiftPostRequest) (domain.PostInput, bool) {
	if b == nil || b.Name == nil || b.Restricted == nil || b.MemberIds == nil {
		return domain.PostInput{}, false
	}
	in := domain.PostInput{Name: *b.Name, Restricted: *b.Restricted, MemberIDs: *b.MemberIds, SharedDepartmentIDs: []int{}}
	if b.SharedDepartmentIds != nil {
		in.SharedDepartmentIDs = *b.SharedDepartmentIds
	}
	return domain.NormalizePost(in)
}

// slotBodyOf は枠の時間と人数を検める（旧 slotBody）。
func slotBodyOf(starts, ends *time.Time, minP, maxP *int) (domain.SlotBody, bool) {
	if starts == nil || ends == nil || minP == nil || maxP == nil {
		return domain.SlotBody{}, false
	}
	b := domain.SlotBody{StartsAt: *starts, EndsAt: *ends, MinPeople: *minP, MaxPeople: *maxP}
	return b, domain.ValidSlotBody(b)
}

func shiftDepartmentDTO(d shiftapp.Department) api.ShiftDepartment {
	return api.ShiftDepartment{Id: d.ID, Name: d.Name, ActivatedAt: d.ActivatedAt}
}

func shiftUnitDTO(u shiftapp.Unit) api.ShiftUnit {
	return api.ShiftUnit{Id: u.ID, DepartmentId: u.DepartmentID, Name: u.Name}
}

func shiftPostDTO(p shiftapp.Post) api.ShiftPost {
	return api.ShiftPost{Id: p.ID, DepartmentId: p.DepartmentID, Name: p.Name, Restricted: p.Restricted,
		MemberIds: p.MemberIDs, SharedDepartmentIds: p.SharedDepartmentIDs}
}

func shiftSlotDTO(r shiftapp.SlotRecord) api.ShiftSlot {
	return api.ShiftSlot{Id: r.ID, DepartmentId: r.DepartmentID, PostId: r.PostID, StartsAt: r.StartsAt, EndsAt: r.EndsAt,
		MinPeople: r.MinPeople, MaxPeople: r.MaxPeople}
}

func shiftSlotsDTO(rs []shiftapp.SlotRecord) []api.ShiftSlot {
	out := make([]api.ShiftSlot, 0, len(rs))
	for _, r := range rs {
		out = append(out, shiftSlotDTO(r))
	}
	return out
}

func (h *ShiftHandler) ListShiftDepartments(ctx context.Context, _ api.ListShiftDepartmentsRequestObject) (api.ListShiftDepartmentsResponseObject, error) {
	list, err := h.Structure.ListDepartments(ctx)
	if err != nil {
		return nil, err
	}
	out := make(api.ListShiftDepartments200JSONResponse, 0, len(list))
	for _, d := range list {
		out = append(out, shiftDepartmentDTO(d))
	}
	return out, nil
}

func (h *ShiftHandler) CreateShiftDepartment(ctx context.Context, req api.CreateShiftDepartmentRequestObject) (api.CreateShiftDepartmentResponseObject, error) {
	name, ok := nameOf(req.Body)
	if !ok {
		return api.CreateShiftDepartment400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	d, err := h.Structure.CreateDepartment(ctx, shiftActor(ctx), name)
	switch {
	case err == nil:
		return api.CreateShiftDepartment201JSONResponse(shiftDepartmentDTO(d)), nil
	case errors.Is(err, domain.ErrNameTaken):
		return api.CreateShiftDepartment409JSONResponse{Error: "name_taken"}, nil
	}
	return nil, err
}

func (h *ShiftHandler) RenameShiftDepartment(ctx context.Context, req api.RenameShiftDepartmentRequestObject) (api.RenameShiftDepartmentResponseObject, error) {
	id, ok := shiftID(req.Id)
	if !ok {
		return api.RenameShiftDepartment404JSONResponse{Error: "not_found"}, nil
	}
	name, ok := nameOf(req.Body)
	if !ok {
		return api.RenameShiftDepartment400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	d, err := h.Structure.RenameDepartment(ctx, shiftActor(ctx), id, name)
	switch {
	case err == nil:
		return api.RenameShiftDepartment200JSONResponse(shiftDepartmentDTO(d)), nil
	case errors.Is(err, domain.ErrNameTaken):
		return api.RenameShiftDepartment409JSONResponse{Error: "name_taken"}, nil
	case errors.Is(err, domain.ErrNotFound):
		return api.RenameShiftDepartment404JSONResponse{Error: "not_found"}, nil
	}
	return nil, err
}

func (h *ShiftHandler) DeleteShiftDepartment(ctx context.Context, req api.DeleteShiftDepartmentRequestObject) (api.DeleteShiftDepartmentResponseObject, error) {
	id, ok := shiftID(req.Id)
	if !ok {
		return api.DeleteShiftDepartment404JSONResponse{LegacyErrorJSONResponse: legacyErr("not_found")}, nil
	}
	err := h.Structure.DeleteDepartment(ctx, shiftActor(ctx), id)
	switch {
	case err == nil:
		return api.DeleteShiftDepartment200JSONResponse{Ok: true}, nil
	case errors.Is(err, domain.ErrInUse):
		return api.DeleteShiftDepartment409JSONResponse{Error: "in_use"}, nil
	case errors.Is(err, domain.ErrNotFound):
		return api.DeleteShiftDepartment404JSONResponse{LegacyErrorJSONResponse: legacyErr("not_found")}, nil
	}
	return nil, err
}

func (h *ShiftHandler) ListShiftUnits(ctx context.Context, _ api.ListShiftUnitsRequestObject) (api.ListShiftUnitsResponseObject, error) {
	list, err := h.Structure.ListUnits(ctx)
	if err != nil {
		return nil, err
	}
	out := make(api.ListShiftUnits200JSONResponse, 0, len(list))
	for _, u := range list {
		out = append(out, shiftUnitDTO(u))
	}
	return out, nil
}

func (h *ShiftHandler) CreateShiftUnit(ctx context.Context, req api.CreateShiftUnitRequestObject) (api.CreateShiftUnitResponseObject, error) {
	deptID, ok := shiftID(req.Id)
	if !ok {
		return api.CreateShiftUnit404JSONResponse{Error: "not_found"}, nil
	}
	name, ok := nameOf(req.Body)
	if !ok {
		return api.CreateShiftUnit400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	u, err := h.Structure.CreateUnit(ctx, shiftActor(ctx), deptID, name)
	switch {
	case err == nil:
		return api.CreateShiftUnit201JSONResponse(shiftUnitDTO(u)), nil
	case errors.Is(err, domain.ErrUnknownDepartment):
		return api.CreateShiftUnit400JSONResponse{LegacyErrorJSONResponse: legacyErr("unknown_department")}, nil
	case errors.Is(err, domain.ErrNameTaken):
		return api.CreateShiftUnit409JSONResponse{Error: "name_taken"}, nil
	}
	return nil, err
}

func (h *ShiftHandler) RenameShiftUnit(ctx context.Context, req api.RenameShiftUnitRequestObject) (api.RenameShiftUnitResponseObject, error) {
	id, ok := shiftID(req.Id)
	if !ok {
		return api.RenameShiftUnit404JSONResponse{Error: "not_found"}, nil
	}
	name, ok := nameOf(req.Body)
	if !ok {
		return api.RenameShiftUnit400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	u, err := h.Structure.RenameUnit(ctx, shiftActor(ctx), id, name)
	switch {
	case err == nil:
		return api.RenameShiftUnit200JSONResponse(shiftUnitDTO(u)), nil
	case errors.Is(err, domain.ErrNameTaken):
		return api.RenameShiftUnit409JSONResponse{Error: "name_taken"}, nil
	case errors.Is(err, domain.ErrNotFound):
		return api.RenameShiftUnit404JSONResponse{Error: "not_found"}, nil
	}
	return nil, err
}

func (h *ShiftHandler) DeleteShiftUnit(ctx context.Context, req api.DeleteShiftUnitRequestObject) (api.DeleteShiftUnitResponseObject, error) {
	id, ok := shiftID(req.Id)
	if !ok {
		return api.DeleteShiftUnit404JSONResponse{LegacyErrorJSONResponse: legacyErr("not_found")}, nil
	}
	err := h.Structure.DeleteUnit(ctx, shiftActor(ctx), id)
	switch {
	case err == nil:
		return api.DeleteShiftUnit200JSONResponse{Ok: true}, nil
	case errors.Is(err, domain.ErrInUse):
		return api.DeleteShiftUnit409JSONResponse{Error: "in_use"}, nil
	case errors.Is(err, domain.ErrNotFound):
		return api.DeleteShiftUnit404JSONResponse{LegacyErrorJSONResponse: legacyErr("not_found")}, nil
	}
	return nil, err
}

// postErrors は持ち場の作成・更新の失敗を、旧 Hono の応答に写す。
func postErrors(err error) (status int, code string, ok bool) {
	switch {
	case errors.Is(err, domain.ErrUnknownDepartment):
		return 400, "unknown_department", true
	case errors.Is(err, domain.ErrMemberNotInDepartment):
		return 400, "member_not_in_department", true
	case errors.Is(err, domain.ErrNameTaken):
		return 409, "name_taken", true
	case errors.Is(err, domain.ErrNotFound):
		return 404, "not_found", true
	}
	return 0, "", false
}

func (h *ShiftHandler) ListShiftPosts(ctx context.Context, req api.ListShiftPostsRequestObject) (api.ListShiftPostsResponseObject, error) {
	dept, ok := positiveQuery(req.Params.DepartmentId)
	if !ok {
		return api.ListShiftPosts400JSONResponse{LegacyErrorJSONResponse: legacyErr("bad_request")}, nil
	}
	list, err := h.Structure.ListPosts(ctx, dept)
	if err != nil {
		return nil, err
	}
	out := make(api.ListShiftPosts200JSONResponse, 0, len(list))
	for _, p := range list {
		out = append(out, shiftPostDTO(p))
	}
	return out, nil
}

func (h *ShiftHandler) CreateShiftPost(ctx context.Context, req api.CreateShiftPostRequestObject) (api.CreateShiftPostResponseObject, error) {
	deptID, ok := shiftID(req.Id)
	if !ok {
		return api.CreateShiftPost404JSONResponse{Error: "not_found"}, nil
	}
	in, ok := postInputOf(req.Body)
	if !ok {
		return api.CreateShiftPost400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	p, err := h.Structure.CreatePost(ctx, shiftActor(ctx), deptID, in)
	if err == nil {
		return api.CreateShiftPost201JSONResponse(shiftPostDTO(p)), nil
	}
	status, code, ok := postErrors(err)
	if !ok {
		return nil, err
	}
	if status == 409 {
		return api.CreateShiftPost409JSONResponse{Error: code}, nil
	}
	return api.CreateShiftPost400JSONResponse{LegacyErrorJSONResponse: legacyErr(code)}, nil
}

func (h *ShiftHandler) UpdateShiftPost(ctx context.Context, req api.UpdateShiftPostRequestObject) (api.UpdateShiftPostResponseObject, error) {
	id, ok := shiftID(req.Id)
	if !ok {
		return api.UpdateShiftPost404JSONResponse{Error: "not_found"}, nil
	}
	in, ok := postInputOf(req.Body)
	if !ok {
		return api.UpdateShiftPost400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	p, err := h.Structure.UpdatePost(ctx, shiftActor(ctx), id, in)
	if err == nil {
		return api.UpdateShiftPost200JSONResponse(shiftPostDTO(p)), nil
	}
	status, code, ok := postErrors(err)
	if !ok {
		return nil, err
	}
	switch status {
	case 404:
		return api.UpdateShiftPost404JSONResponse{Error: code}, nil
	case 409:
		return api.UpdateShiftPost409JSONResponse{Error: code}, nil
	}
	return api.UpdateShiftPost400JSONResponse{LegacyErrorJSONResponse: legacyErr(code)}, nil
}

func (h *ShiftHandler) DeleteShiftPost(ctx context.Context, req api.DeleteShiftPostRequestObject) (api.DeleteShiftPostResponseObject, error) {
	id, ok := shiftID(req.Id)
	if !ok {
		return api.DeleteShiftPost404JSONResponse{LegacyErrorJSONResponse: legacyErr("not_found")}, nil
	}
	err := h.Structure.DeletePost(ctx, shiftActor(ctx), id)
	switch {
	case err == nil:
		return api.DeleteShiftPost200JSONResponse{Ok: true}, nil
	case errors.Is(err, domain.ErrHasSlots):
		return api.DeleteShiftPost409JSONResponse{Error: "has_slots"}, nil
	case errors.Is(err, domain.ErrNotFound):
		return api.DeleteShiftPost404JSONResponse{LegacyErrorJSONResponse: legacyErr("not_found")}, nil
	}
	return nil, err
}

func (h *ShiftHandler) ListShiftSlots(ctx context.Context, req api.ListShiftSlotsRequestObject) (api.ListShiftSlotsResponseObject, error) {
	dept, ok := positiveQuery(req.Params.DepartmentId)
	if !ok {
		return api.ListShiftSlots400JSONResponse{LegacyErrorJSONResponse: legacyErr("bad_request")}, nil
	}
	list, err := h.Structure.ListSlots(ctx, dept)
	if err != nil {
		return nil, err
	}
	return api.ListShiftSlots200JSONResponse(shiftSlotsDTO(list)), nil
}

// GenerateShiftSlots は設定から枠を作る。持ち場は postId（1 つ）と postIds（1〜50 件）を合わせ、重なりを除く。
func (h *ShiftHandler) GenerateShiftSlots(ctx context.Context, req api.GenerateShiftSlotsRequestObject) (api.GenerateShiftSlotsResponseObject, error) {
	b := req.Body
	bad := api.GenerateShiftSlots400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}
	if b == nil || b.Windows == nil || b.SlotMinutes == nil || b.MinPeople == nil || b.MaxPeople == nil {
		return bad, nil
	}
	if b.PostIds != nil && (len(*b.PostIds) < 1 || len(*b.PostIds) > 50) {
		return bad, nil
	}
	var windows []domain.Window
	for _, w := range *b.Windows {
		if w.StartsAt == nil || w.EndsAt == nil {
			return bad, nil
		}
		windows = append(windows, domain.Window{StartsAt: *w.StartsAt, EndsAt: *w.EndsAt})
	}
	if !domain.ValidGenerate(windows, *b.SlotMinutes, *b.MinPeople, *b.MaxPeople) {
		return bad, nil
	}
	// postIds を先に、postId を後ろに足す（旧 Hono と同じ並び。重複はサービスで除く）
	var ids []int
	if b.PostIds != nil {
		ids = append(ids, *b.PostIds...)
	}
	if b.PostId != nil {
		ids = append(ids, *b.PostId)
	}
	created, err := h.Structure.GenerateSlots(ctx, shiftActor(ctx), ids, windows, *b.SlotMinutes, *b.MinPeople, *b.MaxPeople)
	switch {
	case err == nil:
		return api.GenerateShiftSlots201JSONResponse(shiftSlotsDTO(created)), nil
	case errors.Is(err, domain.ErrUnknownPost):
		return api.GenerateShiftSlots400JSONResponse{LegacyErrorJSONResponse: legacyErr("unknown_post")}, nil
	case errors.Is(err, domain.ErrTooManySlots):
		return api.GenerateShiftSlots422JSONResponse{Error: "too_many_slots"}, nil
	case errors.Is(err, domain.ErrOverlap):
		return api.GenerateShiftSlots409JSONResponse{Error: "overlap"}, nil
	}
	return nil, err
}

func (h *ShiftHandler) CopyShiftSlots(ctx context.Context, req api.CopyShiftSlotsRequestObject) (api.CopyShiftSlotsResponseObject, error) {
	b := req.Body
	if b == nil || b.SlotIds == nil || b.ShiftDays == nil || !domain.ValidCopy(*b.SlotIds, *b.ShiftDays) {
		return api.CopyShiftSlots400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	created, err := h.Structure.CopySlots(ctx, shiftActor(ctx), *b.SlotIds, *b.ShiftDays)
	switch {
	case err == nil:
		return api.CopyShiftSlots201JSONResponse(shiftSlotsDTO(created)), nil
	case errors.Is(err, domain.ErrNotFound):
		return api.CopyShiftSlots404JSONResponse{Error: "not_found"}, nil
	case errors.Is(err, domain.ErrOverlap):
		return api.CopyShiftSlots409JSONResponse{Error: "overlap"}, nil
	}
	return nil, err
}

func (h *ShiftHandler) UpdateShiftSlot(ctx context.Context, req api.UpdateShiftSlotRequestObject) (api.UpdateShiftSlotResponseObject, error) {
	id, ok := shiftID(req.Id)
	if !ok {
		return api.UpdateShiftSlot404JSONResponse{Error: "not_found"}, nil
	}
	if req.Body == nil {
		return api.UpdateShiftSlot400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	b, ok := slotBodyOf(req.Body.StartsAt, req.Body.EndsAt, req.Body.MinPeople, req.Body.MaxPeople)
	if !ok {
		return api.UpdateShiftSlot400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	r, err := h.Structure.UpdateSlot(ctx, shiftActor(ctx), id, b)
	switch {
	case err == nil:
		return api.UpdateShiftSlot200JSONResponse(shiftSlotDTO(r)), nil
	case errors.Is(err, domain.ErrNotFound):
		return api.UpdateShiftSlot404JSONResponse{Error: "not_found"}, nil
	case errors.Is(err, domain.ErrOverlap):
		return api.UpdateShiftSlot409JSONResponse{Error: "overlap"}, nil
	}
	return nil, err
}

// DeleteShiftSlot は枠を消す（割り当ても消える）。
func (h *ShiftHandler) DeleteShiftSlot(ctx context.Context, req api.DeleteShiftSlotRequestObject) (api.DeleteShiftSlotResponseObject, error) {
	id, ok := shiftID(req.Id)
	if !ok {
		return api.DeleteShiftSlot404JSONResponse{LegacyErrorJSONResponse: legacyErr("not_found")}, nil
	}
	err := h.Structure.DeleteSlot(ctx, shiftActor(ctx), id)
	switch {
	case err == nil:
		return api.DeleteShiftSlot200JSONResponse{Ok: true}, nil
	case errors.Is(err, domain.ErrNotFound):
		return api.DeleteShiftSlot404JSONResponse{LegacyErrorJSONResponse: legacyErr("not_found")}, nil
	}
	return nil, err
}

// DeleteDepartmentSlots は部門の枠をすべて消す（bulk）。dept は正の整数でなければ 400。
func (h *ShiftHandler) DeleteDepartmentSlots(ctx context.Context, req api.DeleteDepartmentSlotsRequestObject) (api.DeleteDepartmentSlotsResponseObject, error) {
	dept, ok := positiveQuery(req.Params.Dept)
	if !ok || dept == nil {
		return api.DeleteDepartmentSlots400JSONResponse{LegacyErrorJSONResponse: legacyErr("bad_request")}, nil
	}
	n, err := h.Structure.DeleteDepartmentSlots(ctx, shiftActor(ctx), *dept)
	if err != nil {
		return nil, err
	}
	return api.DeleteDepartmentSlots200JSONResponse{Deleted: n}, nil
}

// GetMyShifts は本人の確定済みのシフト（下書きは出さない）と公開日時。
func (h *ShiftHandler) GetMyShifts(ctx context.Context, _ api.GetMyShiftsRequestObject) (api.GetMyShiftsResponseObject, error) {
	uid, ok := legacyUserID(ctx)
	if !ok {
		unauthorizedLegacy(ctx)
		return nil, nil
	}
	mine, err := h.Structure.MyShifts(ctx, uid)
	if err != nil {
		return nil, err
	}
	out := api.ShiftMyShifts{Shifts: make([]api.ShiftMyShift, 0, len(mine.Shifts)), PublishedAt: mine.PublishedAt,
		Changes: make([]api.ShiftChange, 0, len(mine.Changes))}
	for _, m := range mine.Shifts {
		out.Shifts = append(out.Shifts, api.ShiftMyShift{SlotId: m.SlotID, StartsAt: m.StartsAt, EndsAt: m.EndsAt,
			Department: m.Department, PostId: m.PostID, Post: m.Post})
	}
	for _, c := range mine.Changes {
		out.Changes = append(out.Changes, api.ShiftChange{Id: c.ID, Before: shiftChangeAt(c.Before), After: shiftChangeAt(c.After)})
	}
	return api.GetMyShifts200JSONResponse(out), nil
}

func shiftChangeAt(at *shiftapp.ShiftChangeAt) *api.ShiftChangeAt {
	if at == nil {
		return nil
	}
	return &api.ShiftChangeAt{PostId: at.PostID, Post: at.Post, StartsAt: at.StartsAt, EndsAt: at.EndsAt}
}

// AckMyShiftChanges は本人が見た変更を確認済みにする。
func (h *ShiftHandler) AckMyShiftChanges(ctx context.Context, req api.AckMyShiftChangesRequestObject) (api.AckMyShiftChangesResponseObject, error) {
	uid, ok := legacyUserID(ctx)
	if !ok {
		unauthorizedLegacy(ctx)
		return nil, nil
	}
	if req.Body == nil || len(req.Body.Ids) == 0 || len(req.Body.Ids) > 500 {
		return api.AckMyShiftChanges400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	for _, id := range req.Body.Ids {
		if id < 1 || id > math.MaxInt32 {
			return api.AckMyShiftChanges400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
		}
	}
	if err := h.Structure.AckShiftChanges(ctx, uid, req.Body.Ids); err != nil {
		return nil, err
	}
	return api.AckMyShiftChanges204Response{}, nil
}
