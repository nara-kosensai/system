package app

import (
	"context"
	"errors"
	"strconv"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/api"
	"github.com/fumikun/hr/services/system/internal/identity/port"
	"github.com/fumikun/hr/services/system/internal/shift/domain"
)

// 利用者（旧 Hono の admin の routes.ts の users・identity・slots の追加・audit）・有効化・初回確認（旧 /api/me）の API。
// 旧 URL は legacy_shift.go と legacy_users.go が書き換えて、ここに届ける。エラーの形と code は旧 Hono と同じ。

// adminGate は旧 Hono の requireUser・requireConfirmed を確かめる（管理者かどうかは authz が先に見ている）。
// ログインできない・旧 users の行がない・有効化されていない人は 401、初回確認が済んでいない人は 403 onboarding_required。
func (h *ShiftHandler) adminGate(ctx context.Context) (gateResult, error) {
	uid, ok := legacyUserID(ctx)
	if !ok {
		return gateUnauthorized, nil
	}
	active, err := h.Users.Active(ctx, uid)
	if err != nil {
		return 0, err
	}
	if !active {
		return gateUnauthorized, nil
	}
	confirmed, err := h.Users.Confirmed(ctx, uid)
	if err != nil {
		return 0, err
	}
	if !confirmed {
		return gateOnboarding, nil
	}
	return gateOK, nil
}

type gateResult int

const (
	gateOK gateResult = iota + 1
	gateUnauthorized
	gateOnboarding
)

func adminUserDTO(u domain.User) api.AdminUser {
	roles := make([]api.AdminUserRole, 0, len(u.Roles))
	for _, r := range u.Roles {
		roles = append(roles, api.AdminUserRole{DepartmentId: r.DepartmentID, Kind: api.AdminUserRoleKind(r.Kind),
			Position: r.Position, RequiresAvailability: r.RequiresAvailability, UnitId: r.UnitID})
	}
	groups := make([]api.AdminUserGroup, 0, len(u.Groups))
	for _, g := range u.Groups {
		groups = append(groups, api.AdminUserGroup{Code: api.AdminUserGroupCode(g.Code), Title: g.Title})
	}
	return api.AdminUser{Id: u.ID, PersonId: (*uuid.UUID)(u.PersonID), Email: u.Email, Name: u.Name, IsAdmin: u.IsAdmin,
		TargetMinutes: u.TargetMinutes, MaxMinutes: u.MaxMinutes, Roles: roles, Groups: groups}
}

func adminUserInputPreview(u domain.UserInput) api.AdminUserInput {
	roles := make([]api.AdminUserRoleInput, 0, len(u.Roles))
	for _, r := range u.Roles {
		dept, kind, req := r.DepartmentID, r.Kind, r.RequiresAvailability
		roles = append(roles, api.AdminUserRoleInput{DepartmentId: &dept, Kind: &kind, Position: r.Position,
			RequiresAvailability: &req, UnitId: r.UnitID})
	}
	email, name, isAdmin := u.Email, u.Name, u.IsAdmin
	return api.AdminUserInput{Email: &email, IsAdmin: &isAdmin, MaxMinutes: u.MaxMinutes, Name: &name,
		Roles: &roles, TargetMinutes: u.TargetMinutes}
}

// adminUserInputOf は利用者の入力を検める（旧 userSchema）。形が合わなければ ok=false（400）。
func adminUserInputOf(b *api.AdminUserInput) (domain.UserInput, bool) {
	if b == nil || b.Email == nil || b.Name == nil || b.IsAdmin == nil || b.Roles == nil {
		return domain.UserInput{}, false
	}
	in := domain.UserInput{Email: *b.Email, Name: *b.Name, IsAdmin: *b.IsAdmin,
		TargetMinutes: b.TargetMinutes, MaxMinutes: b.MaxMinutes}
	if b.Groups != nil {
		in.GroupsSet = true
		for _, g := range *b.Groups {
			title := ""
			if g.Title != nil {
				title = *g.Title
			}
			in.Groups = append(in.Groups, domain.UserGroup{Code: string(g.Code), Title: title})
		}
	}
	for _, r := range *b.Roles {
		if r.DepartmentId == nil || r.RequiresAvailability == nil {
			return domain.UserInput{}, false
		}
		kind := "general"
		if r.Kind != nil {
			kind = *r.Kind
		}
		in.Roles = append(in.Roles, domain.UserRole{DepartmentID: *r.DepartmentId,
			RequiresAvailability: *r.RequiresAvailability, Kind: kind, Position: r.Position, UnitID: r.UnitId})
	}
	return domain.CheckUser(in)
}

func (h *ShiftHandler) ListAdminUsers(ctx context.Context, _ api.ListAdminUsersRequestObject) (api.ListAdminUsersResponseObject, error) {
	gate, err := h.adminGate(ctx)
	if err != nil {
		return nil, err
	}
	switch gate {
	case gateUnauthorized:
		unauthorizedLegacy(ctx)
		return nil, nil
	case gateOnboarding:
		return api.ListAdminUsers403JSONResponse{LegacyErrorJSONResponse: onboardingRequired()}, nil
	}
	users, err := h.Users.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	out := make(api.ListAdminUsers200JSONResponse, 0, len(users))
	for _, u := range users {
		out = append(out, adminUserDTO(u))
	}
	return out, nil
}

func (h *ShiftHandler) CreateAdminUser(ctx context.Context, req api.CreateAdminUserRequestObject) (api.CreateAdminUserResponseObject, error) {
	gate, err := h.adminGate(ctx)
	if err != nil {
		return nil, err
	}
	switch gate {
	case gateUnauthorized:
		unauthorizedLegacy(ctx)
		return nil, nil
	case gateOnboarding:
		return api.CreateAdminUser403JSONResponse{Error: "onboarding_required"}, nil
	}
	in, ok := adminUserInputOf(req.Body)
	if !ok {
		return api.CreateAdminUser400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	u, err := h.Users.CreateUser(ctx, shiftActor(ctx), in)
	switch {
	case err == nil:
		return api.CreateAdminUser201JSONResponse(adminUserDTO(u)), nil
	case errors.Is(err, domain.ErrUnknownUnit):
		return api.CreateAdminUser400JSONResponse{LegacyErrorJSONResponse: legacyErr("unknown_unit")}, nil
	case errors.Is(err, domain.ErrEmailTaken):
		return api.CreateAdminUser409JSONResponse{Error: "email_taken"}, nil
	case errors.Is(err, domain.ErrStudentNoTaken):
		return api.CreateAdminUser409JSONResponse{Error: "student_no_taken"}, nil
	}
	return nil, err
}

func (h *ShiftHandler) UpdateAdminUser(ctx context.Context, req api.UpdateAdminUserRequestObject) (api.UpdateAdminUserResponseObject, error) {
	gate, err := h.adminGate(ctx)
	if err != nil {
		return nil, err
	}
	switch gate {
	case gateUnauthorized:
		unauthorizedLegacy(ctx)
		return nil, nil
	case gateOnboarding:
		return api.UpdateAdminUser403JSONResponse{Error: "onboarding_required"}, nil
	}
	id, ok := shiftID(req.Id)
	if !ok {
		return api.UpdateAdminUser404JSONResponse{Error: "not_found"}, nil
	}
	in, ok := adminUserInputOf(req.Body)
	if !ok {
		return api.UpdateAdminUser400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	u, err := h.Users.UpdateUser(ctx, shiftActor(ctx), id, in)
	switch {
	case err == nil:
		return api.UpdateAdminUser200JSONResponse(adminUserDTO(u)), nil
	case errors.Is(err, domain.ErrCannotDemoteSelf):
		return api.UpdateAdminUser400JSONResponse{LegacyErrorJSONResponse: legacyErr("cannot_demote_self")}, nil
	case errors.Is(err, domain.ErrUnknownUnit):
		return api.UpdateAdminUser400JSONResponse{LegacyErrorJSONResponse: legacyErr("unknown_unit")}, nil
	case errors.Is(err, domain.ErrNotFound):
		return api.UpdateAdminUser404JSONResponse{Error: "not_found"}, nil
	case errors.Is(err, domain.ErrEmailTaken):
		return api.UpdateAdminUser409JSONResponse{Error: "email_taken"}, nil
	case errors.Is(err, domain.ErrStudentNoTaken):
		return api.UpdateAdminUser409JSONResponse{Error: "student_no_taken"}, nil
	}
	return nil, err
}

func (h *ShiftHandler) DeleteAdminUser(ctx context.Context, req api.DeleteAdminUserRequestObject) (api.DeleteAdminUserResponseObject, error) {
	gate, err := h.adminGate(ctx)
	if err != nil {
		return nil, err
	}
	switch gate {
	case gateUnauthorized:
		unauthorizedLegacy(ctx)
		return nil, nil
	case gateOnboarding:
		return api.DeleteAdminUser403JSONResponse{Error: "onboarding_required"}, nil
	}
	id, ok := shiftID(req.Id)
	if !ok {
		return api.DeleteAdminUser404JSONResponse{Error: "not_found"}, nil
	}
	err = h.Users.DeleteUser(ctx, shiftActor(ctx), id)
	switch {
	case err == nil:
		return api.DeleteAdminUser200JSONResponse{Ok: true}, nil
	case errors.Is(err, domain.ErrCannotDeleteSelf):
		return api.DeleteAdminUser400JSONResponse{LegacyErrorJSONResponse: legacyErr("cannot_delete_self")}, nil
	case errors.Is(err, domain.ErrNotFound):
		return api.DeleteAdminUser404JSONResponse{Error: "not_found"}, nil
	}
	return nil, err
}

// onboardingRequired は旧 Hono の 403 onboarding_required の応答（管理者の API の共通）。
func onboardingRequired() api.LegacyErrorJSONResponse { return legacyErr("onboarding_required") }

// ImportAdminUsers は利用者の CSV を取り込む（旧 POST /api/admin/users/import）。csv は 1,000,000 文字（UTF-16）まで。
func (h *ShiftHandler) ImportAdminUsers(ctx context.Context, req api.ImportAdminUsersRequestObject) (api.ImportAdminUsersResponseObject, error) {
	gate, err := h.adminGate(ctx)
	if err != nil {
		return nil, err
	}
	switch gate {
	case gateUnauthorized:
		unauthorizedLegacy(ctx)
		return nil, nil
	case gateOnboarding:
		return api.ImportAdminUsers403JSONResponse{Error: "onboarding_required"}, nil
	}
	if req.Body == nil || req.Body.Csv == nil || domain.UTF16Len(*req.Body.Csv) > maxUserCSVUnits {
		return api.ImportAdminUsers400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	dryRun := req.Body.DryRun != nil && *req.Body.DryRun
	res, err := h.Users.ImportUsers(ctx, shiftActor(ctx), *req.Body.Csv, dryRun)
	switch {
	case errors.Is(err, domain.ErrCannotDemoteSelf):
		return api.ImportAdminUsers400JSONResponse{LegacyErrorJSONResponse: legacyErr("cannot_demote_self")}, nil
	case errors.Is(err, domain.ErrStudentNoTaken):
		return api.ImportAdminUsers409JSONResponse{Error: "student_no_taken"}, nil
	case err != nil:
		return nil, err
	}
	if len(res.Errors) > 0 {
		out := api.ImportAdminUsers422JSONResponse{Errors: []api.CsvError{}}
		for _, e := range res.Errors {
			out.Errors = append(out.Errors, api.CsvError{Line: e.Line, Message: e.Message})
		}
		return out, nil
	}
	if res.DryRun {
		preview := make([]api.AdminUserInput, 0, len(res.Preview))
		for _, u := range res.Preview {
			preview = append(preview, adminUserInputPreview(u))
		}
		valid := len(res.Preview)
		return api.ImportAdminUsers200JSONResponse{Valid: &valid, Preview: &preview}, nil
	}
	created, updated := res.Created, res.Updated
	return api.ImportAdminUsers200JSONResponse{Created: &created, Updated: &updated}, nil
}

// maxUserCSVUnits は CSV の文字数の上限（UTF-16 単位。旧 zod の max(1_000_000)）。
const maxUserCSVUnits = 1_000_000

func (h *ShiftHandler) ClearAdminUserIdentity(ctx context.Context, req api.ClearAdminUserIdentityRequestObject) (api.ClearAdminUserIdentityResponseObject, error) {
	gate, err := h.adminGate(ctx)
	if err != nil {
		return nil, err
	}
	switch gate {
	case gateUnauthorized:
		unauthorizedLegacy(ctx)
		return nil, nil
	case gateOnboarding:
		return api.ClearAdminUserIdentity403JSONResponse{LegacyErrorJSONResponse: onboardingRequired()}, nil
	}
	id, ok := shiftID(req.Id)
	if !ok {
		return api.ClearAdminUserIdentity404JSONResponse{Error: "not_found"}, nil
	}
	cleared, err := h.Users.ClearIdentity(ctx, shiftActor(ctx), id)
	if err != nil {
		return nil, err
	}
	if !cleared {
		return api.ClearAdminUserIdentity404JSONResponse{Error: "not_found"}, nil
	}
	return api.ClearAdminUserIdentity200JSONResponse{Ok: true}, nil
}

func (h *ShiftHandler) GetAdminActivation(ctx context.Context, _ api.GetAdminActivationRequestObject) (api.GetAdminActivationResponseObject, error) {
	gate, err := h.adminGate(ctx)
	if err != nil {
		return nil, err
	}
	switch gate {
	case gateUnauthorized:
		unauthorizedLegacy(ctx)
		return nil, nil
	case gateOnboarding:
		return api.GetAdminActivation403JSONResponse{LegacyErrorJSONResponse: onboardingRequired()}, nil
	}
	v, err := h.Users.Activation(ctx)
	if err != nil {
		return nil, err
	}
	out := api.AdminActivation{Now: v.Now, Departments: []api.ActivationDepartment{}, Users: []api.ActivationUser{}}
	for _, d := range v.Departments {
		out.Departments = append(out.Departments, api.ActivationDepartment{DepartmentId: d.DepartmentID, Name: d.Name,
			Members: d.Members, ActivatedAt: d.ActivatedAt, Status: d.Status})
	}
	for _, u := range v.Users {
		out.Users = append(out.Users, api.ActivationUser{UserId: u.UserID, ActivatedAt: u.ActivatedAt, Status: u.Status,
			Via: viaOrNil(u.Via), At: u.At})
	}
	return api.GetAdminActivation200JSONResponse(out), nil
}

// viaOrNil は有効にしている元（空なら null）。
func viaOrNil(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

func (h *ShiftHandler) SetAdminActivation(ctx context.Context, req api.SetAdminActivationRequestObject) (api.SetAdminActivationResponseObject, error) {
	gate, err := h.adminGate(ctx)
	if err != nil {
		return nil, err
	}
	switch gate {
	case gateUnauthorized:
		unauthorizedLegacy(ctx)
		return nil, nil
	case gateOnboarding:
		return api.SetAdminActivation403JSONResponse{Error: "onboarding_required"}, nil
	}
	b := req.Body
	if b == nil || b.Target == nil || b.Ids == nil || b.Mode == nil {
		return api.SetAdminActivation400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	target, mode := *b.Target, *b.Mode
	if target != "users" || (mode != "now" && mode != "at" && mode != "off") ||
		len(*b.Ids) < 1 || len(*b.Ids) > 500 || (mode == "at" && b.At == nil) {
		return api.SetAdminActivation400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	ids := uniqueInOrder(*b.Ids)
	updated, activatedAt, err := h.Users.SetActivation(ctx, shiftActor(ctx), ids, mode, b.At)
	switch {
	case err == nil:
		return api.SetAdminActivation200JSONResponse{Updated: updated, ActivatedAt: activatedAt}, nil
	case errors.Is(err, domain.ErrNotFound):
		return api.SetAdminActivation404JSONResponse{Error: "not_found"}, nil
	}
	return nil, err
}

// uniqueInOrder は ID の重複を除く（順は入力のまま。旧 new Set と同じ）。
func uniqueInOrder(xs []int) []int {
	seen := map[int]bool{}
	out := make([]int, 0, len(xs))
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

func (h *ShiftHandler) ListAdminAudit(ctx context.Context, req api.ListAdminAuditRequestObject) (api.ListAdminAuditResponseObject, error) {
	gate, err := h.adminGate(ctx)
	if err != nil {
		return nil, err
	}
	switch gate {
	case gateUnauthorized:
		unauthorizedLegacy(ctx)
		return nil, nil
	case gateOnboarding:
		return api.ListAdminAudit403JSONResponse{Error: "onboarding_required"}, nil
	}
	limit := 50
	if req.Params.Limit != nil {
		n, err := strconv.Atoi(*req.Params.Limit)
		if err != nil || n < 1 || n > 200 {
			return api.ListAdminAudit400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
		}
		limit = n
	}
	var before *int
	if req.Params.Before != nil {
		n, err := strconv.Atoi(*req.Params.Before)
		if err != nil && *req.Params.Before != "" {
			return api.ListAdminAudit400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
		}
		before = &n
	}
	rows, err := h.Users.AuditLogs(ctx, shiftActor(ctx), limit, before)
	if err != nil {
		return nil, err
	}
	out := make(api.ListAdminAudit200JSONResponse, 0, len(rows))
	for _, r := range rows {
		row := api.AdminAuditRow{Id: r.ID, ActorId: r.ActorID, Action: r.Action, Target: r.Target,
			CreatedAt: r.CreatedAt, ActorName: r.ActorName}
		if r.Before != nil {
			m := r.Before
			row.Before = &m
		}
		if r.After != nil {
			m := r.After
			row.After = &m
		}
		out = append(out, row)
	}
	return out, nil
}

// CreateShiftSlot は持ち場に枠を1件作る（旧 POST /api/admin/slots）。
func (h *ShiftHandler) CreateShiftSlot(ctx context.Context, req api.CreateShiftSlotRequestObject) (api.CreateShiftSlotResponseObject, error) {
	gate, err := h.adminGate(ctx)
	if err != nil {
		return nil, err
	}
	switch gate {
	case gateUnauthorized:
		unauthorizedLegacy(ctx)
		return nil, nil
	case gateOnboarding:
		return api.CreateShiftSlot403JSONResponse{Error: "onboarding_required"}, nil
	}
	b := req.Body
	if b == nil || b.PostId == nil || b.StartsAt == nil || b.EndsAt == nil || b.MinPeople == nil || b.MaxPeople == nil {
		return api.CreateShiftSlot400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	body := domain.SlotBody{StartsAt: *b.StartsAt, EndsAt: *b.EndsAt, MinPeople: *b.MinPeople, MaxPeople: *b.MaxPeople}
	if !domain.ValidSlotBody(body) {
		return api.CreateShiftSlot400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	rec, err := h.Structure.CreateSlot(ctx, shiftActor(ctx), *b.PostId, body)
	switch {
	case err == nil:
		return api.CreateShiftSlot201JSONResponse(shiftSlotDTO(rec)), nil
	case errors.Is(err, domain.ErrUnknownPost):
		return api.CreateShiftSlot400JSONResponse{LegacyErrorJSONResponse: legacyErr("unknown_post")}, nil
	case errors.Is(err, domain.ErrOverlap):
		return api.CreateShiftSlot409JSONResponse{Error: "overlap"}, nil
	}
	return nil, err
}

// GetMeSession は旧 GET /api/me（ログイン中の人と、初回確認の状態）。旧 users の行がない人・ログインできない人は 401。
func (h *ShiftHandler) GetMeSession(ctx context.Context, _ api.GetMeSessionRequestObject) (api.GetMeSessionResponseObject, error) {
	uid, ok := legacyUserID(ctx)
	if !ok {
		unauthorizedLegacy(ctx)
		return nil, nil
	}
	p := port.PrincipalFrom(ctx)
	me, ok, err := h.Users.LegacyMe(ctx, uid, p != nil && p.IsAdmin)
	if err != nil {
		return nil, err
	}
	if !ok {
		unauthorizedLegacy(ctx)
		return nil, nil
	}
	return api.GetMeSession200JSONResponse{Id: me.ID, Email: me.Email, Name: me.Name, IsAdmin: me.IsAdmin, Confirmed: me.Confirmed,
		Impersonator: impersonatorOf(p)}, nil
}

// GetMeOnboarding は旧 GET /api/me/onboarding（初回確認の状態と、希望の入力が要る役職）。
func (h *ShiftHandler) GetMeOnboarding(ctx context.Context, _ api.GetMeOnboardingRequestObject) (api.GetMeOnboardingResponseObject, error) {
	uid, ok := legacyUserID(ctx)
	if !ok {
		unauthorizedLegacy(ctx)
		return nil, nil
	}
	v, ok, err := h.Users.Onboarding(ctx, uid)
	if err != nil {
		return nil, err
	}
	if !ok {
		unauthorizedLegacy(ctx)
		return nil, nil
	}
	roles := make([]api.MeOnboardingRole, 0, len(v.Roles))
	for _, r := range v.Roles {
		roles = append(roles, api.MeOnboardingRole{DepartmentId: r.DepartmentID, Name: r.Name, RequiresAvailability: r.RequiresAvailability})
	}
	return api.GetMeOnboarding200JSONResponse{Confirmed: v.Confirmed, Roles: roles}, nil
}

// ConfirmMeOnboarding は旧 POST /api/me/onboarding/confirm（初回確認を済ませる）。
func (h *ShiftHandler) ConfirmMeOnboarding(ctx context.Context, _ api.ConfirmMeOnboardingRequestObject) (api.ConfirmMeOnboardingResponseObject, error) {
	uid, ok := legacyUserID(ctx)
	if !ok {
		unauthorizedLegacy(ctx)
		return nil, nil
	}
	done, err := h.Users.ConfirmOnboarding(ctx, uid)
	if err != nil {
		return nil, err
	}
	if !done {
		unauthorizedLegacy(ctx)
		return nil, nil
	}
	return api.ConfirmMeOnboarding200JSONResponse{Confirmed: true}, nil
}
