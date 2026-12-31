package app

import (
	"context"
	"errors"
	"strings"
	"time"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/services/system/internal/api"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

// 団体ごとの締切の延長（11-FR-87）の HTTP。SubmissionHandler の一部。管理者だけ（x-authz）。

// ListDueExtensions はフォームの締切と、延ばした団体を返す。
func (h *SubmissionHandler) ListDueExtensions(ctx context.Context, req api.ListDueExtensionsRequestObject) (api.ListDueExtensionsResponseObject, error) {
	due, list, err := h.Svc.DueExtensions(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	out := api.ListDueExtensions200JSONResponse{DueAt: due, Items: make([]api.DueExtension, 0, len(list))}
	for _, e := range list {
		out.Items = append(out.Items, api.DueExtension{ParticipationId: e.ParticipationID, OrganizationName: e.OrganizationName,
			ParticipationName: e.ParticipationName, DueAt: e.DueAt, Reason: e.Reason, GrantedByName: e.GrantedByName, UpdatedAt: e.UpdatedAt})
	}
	return out, nil
}

// ExtendDue は選んだ団体の締切を延ばす。
func (h *SubmissionHandler) ExtendDue(ctx context.Context, req api.ExtendDueRequestObject) (api.ExtendDueResponseObject, error) {
	p := port.PrincipalFrom(ctx)
	if p == nil {
		return nil, errors.New("submission: not authenticated")
	}
	reason := ""
	if req.Body.Reason != nil {
		reason = strings.TrimSpace(*req.Body.Reason)
	}
	if err := h.Svc.ExtendDue(ctx, p.PersonID, req.Id, req.Body.ParticipationIds, req.Body.DueAt, reason); err != nil {
		return nil, err
	}
	h.recordDue(ctx, p, "requirement.due_extend", req.Id.String(),
		map[string]any{"participationIds": req.Body.ParticipationIds, "dueAt": req.Body.DueAt.Format(time.RFC3339)})
	return api.ExtendDue204Response{}, nil
}

// CancelDueExtension は延長を取り消す。
func (h *SubmissionHandler) CancelDueExtension(ctx context.Context, req api.CancelDueExtensionRequestObject) (api.CancelDueExtensionResponseObject, error) {
	p := port.PrincipalFrom(ctx)
	if p == nil {
		return nil, errors.New("submission: not authenticated")
	}
	if err := h.Svc.CancelDueExtension(ctx, req.Id, req.ParticipationId); err != nil {
		return nil, err
	}
	h.recordDue(ctx, p, "requirement.due_extension_cancel", req.Id.String(), map[string]any{"participationId": req.ParticipationId.String()})
	return api.CancelDueExtension204Response{}, nil
}

// recordDue は締切の延長を操作履歴に残す。理由は個人の情報を含みうるので入れない。失敗はログに残すだけにする。
func (h *SubmissionHandler) recordDue(ctx context.Context, by *port.Principal, action, id string, changes map[string]any) {
	e := auditport.Event{ActorPersonID: by.PersonID, ActorSessionID: by.SessionID, Action: action, ResourceKind: "requirement",
		ResourceID: id, Result: "success", RequestID: httpx.RequestID(ctx), Changes: changes}
	if err := h.Audit.Record(ctx, e); err != nil && h.Log != nil {
		h.Log.ErrorContext(ctx, "締切の延長を操作履歴に記録できませんでした", "err", err)
	}
}
