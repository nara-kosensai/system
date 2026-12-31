package app

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/fumikun/hr/libs/go/platform/outbox"
	accountsclient "github.com/fumikun/hr/services/system/internal/accounts/client"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	privacydomain "github.com/fumikun/hr/services/system/internal/privacy/domain"

	"github.com/google/wire"

	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/api"
	"github.com/fumikun/hr/services/system/internal/identity/port"
	privacypg "github.com/fumikun/hr/services/system/internal/privacy/adapter/out/pg"
	privacyapp "github.com/fumikun/hr/services/system/internal/privacy/app"
)

// PrivacySet は本人のデータの閲覧（19-FR-64）と保存期限の延長（19-FR-62）の組み立て。
var PrivacySet = wire.NewSet(ProvidePrivacy, ProvideExtensions, ProvideWithdrawals, wire.Struct(new(PrivacyHandler), "*"))

// ProvidePrivacy は本人のデータを集めるユースケースを組み立てる。
func ProvidePrivacy(r *tx.PgxRunner, c clock.Clock) *privacyapp.Service {
	return &privacyapp.Service{Store: privacypg.NewStore(r), Now: c.Now}
}

// ProvideExtensions は保存期限の延長の申請と承認を組み立てる（19-FR-62）。
// ProvideWithdrawals は本人の退会を組み立てる（19-FR-64）。
// acc が nil なら KOS だけを退会させる（Kosensai ID と連携しない）。失敗したときの再試行は ob に書く。
func ProvideWithdrawals(r *tx.PgxRunner, c clock.Clock, acc *accountsclient.Client, ob outbox.Publisher, log *slog.Logger) *privacyapp.Withdrawals {
	w := &privacyapp.Withdrawals{Store: privacypg.NewWithdrawStore(r), Now: c.Now, Outbox: ob, Log: log}
	if acc != nil {
		w.Accounts = accountWithdrawer{C: acc}
	}
	return w
}

func ProvideExtensions(r *tx.PgxRunner, c clock.Clock) *privacyapp.Extensions {
	return &privacyapp.Extensions{Store: privacypg.NewExtensionStore(r), Now: c.Now}
}

// PrivacyHandler は本人のデータの閲覧と、保存期限の延長の API。
type PrivacyHandler struct {
	Svc   *privacyapp.Service
	Ext   *privacyapp.Extensions
	Wd    *privacyapp.Withdrawals
	Audit auditport.Recorder
	Log   *slog.Logger
}

// WithdrawMe は本人を退会させる（19-FR-64）。承認と提出の記録は残す。
func (h *PrivacyHandler) WithdrawMe(ctx context.Context, _ api.WithdrawMeRequestObject) (api.WithdrawMeResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if err := h.Wd.Withdraw(ctx, by.PersonID); err != nil {
		return nil, err
	}
	h.record(ctx, by, "person.withdraw", by.PersonID, nil)
	return api.WithdrawMe204Response{}, nil
}

// ListRetentionExtensions は保存期限の延長の申請の一覧（管理者）。
func (h *PrivacyHandler) ListRetentionExtensions(ctx context.Context, _ api.ListRetentionExtensionsRequestObject) (api.ListRetentionExtensionsResponseObject, error) {
	list, err := h.Ext.List(ctx)
	if err != nil {
		return nil, err
	}
	out := api.ListRetentionExtensions200JSONResponse{}
	for _, e := range list {
		out = append(out, extensionJSON(e))
	}
	return out, nil
}

// RequestRetentionExtension は保存期限の延長を申請する（管理者）。理由は必須。
func (h *PrivacyHandler) RequestRetentionExtension(ctx context.Context, req api.RequestRetentionExtensionRequestObject) (api.RequestRetentionExtensionResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	e, err := h.Ext.Request(ctx, by.PersonID, uuid.UUID(req.Body.FiscalYearId), req.Body.Until.Time, req.Body.Reason)
	if err != nil {
		return nil, err
	}
	h.record(ctx, by, "retention.extension.request", e.ID, map[string]any{"until": e.Until.Format("2006-01-02")})
	return api.RequestRetentionExtension201JSONResponse(extensionJSON(e)), nil
}

// ApproveRetentionExtension は延長を承認し、保存期限を延ばす（申請した人と別の管理者だけ）。
func (h *PrivacyHandler) ApproveRetentionExtension(ctx context.Context, req api.ApproveRetentionExtensionRequestObject) (api.ApproveRetentionExtensionResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if err := h.Ext.Approve(ctx, by.PersonID, req.Id); err != nil {
		return nil, err
	}
	h.record(ctx, by, "retention.extension.approve", req.Id, nil)
	return api.ApproveRetentionExtension204Response{}, nil
}

// RejectRetentionExtension は延長の申請を却下する（期限は変わらない）。
func (h *PrivacyHandler) RejectRetentionExtension(ctx context.Context, req api.RejectRetentionExtensionRequestObject) (api.RejectRetentionExtensionResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if err := h.Ext.Reject(ctx, req.Id); err != nil {
		return nil, err
	}
	h.record(ctx, by, "retention.extension.reject", req.Id, nil)
	return api.RejectRetentionExtension204Response{}, nil
}

// record は延長の操作を操作履歴に残す。決まった後の記録なので、失敗はログに残すだけにする。
func (h *PrivacyHandler) record(ctx context.Context, by *port.Principal, action string, id uuid.UUID, changes map[string]any) {
	if h.Audit == nil {
		return
	}
	e := auditport.Event{
		ActorPersonID:  by.PersonID,
		ActorSessionID: by.SessionID,
		Action:         action,
		ResourceKind:   "retention_extension",
		ResourceID:     id.String(),
		Result:         "success",
		RequestID:      httpx.RequestID(ctx),
		Changes:        changes,
	}
	if err := h.Audit.Record(ctx, e); err != nil && h.Log != nil {
		h.Log.ErrorContext(ctx, "保存期限の操作を操作履歴に記録できませんでした", "err", err)
	}
}

// extensionJSON は延長の申請を応答の形にする。
func extensionJSON(e privacyapp.Extension) api.RetentionExtension {
	return api.RetentionExtension{Id: e.ID, FiscalYearId: e.FiscalYearID, Until: openapi_types.Date{Time: e.Until}, Reason: e.Reason,
		Status: api.RetentionExtensionStatus(e.Status), RequestedBy: e.RequestedBy, RequestedAt: e.RequestedAt,
		ApprovedBy: e.ApprovedBy, DecidedAt: e.DecidedAt}
}

// privacyProblem は延長・保存期限のエラーを応答に対応させる（problemOf から呼ぶ）。
func privacyProblem(err error) (status int, typ, title string, ok bool) {
	switch {
	case errors.Is(err, privacydomain.ErrInvalidExtension):
		return http.StatusBadRequest, "invalid-retention-extension", "invalid retention extension", true
	case errors.Is(err, privacydomain.ErrSelfApproval):
		return http.StatusForbidden, "self-approval", "the requester cannot approve their own extension", true
	case errors.Is(err, privacydomain.ErrExtensionDecided):
		return http.StatusConflict, "extension-decided", "the extension is already decided", true
	case errors.Is(err, privacydomain.ErrWithdrawNotAllowed):
		return http.StatusConflict, "withdraw-not-allowed", "the person cannot withdraw", true
	case errors.Is(err, privacydomain.ErrLastAdmin):
		return http.StatusConflict, "last-admin", "the last active administrator cannot withdraw", true
	case errors.Is(err, privacydomain.ErrRepresentative):
		return http.StatusConflict, "representative-admin-only", "an administrator must change the representative before withdrawing", true
	case errors.Is(err, privacydomain.ErrExtensionNotFound):
		return http.StatusNotFound, "not-found", "not found", true
	}
	return 0, "", "", false
}

// GetMyData は本人のデータを返す（19-FR-64）。対象は、認証された本人だけ。
func (h *PrivacyHandler) GetMyData(ctx context.Context, _ api.GetMyDataRequestObject) (api.GetMyDataResponseObject, error) {
	p := port.PrincipalFrom(ctx)
	ex, err := h.Svc.Export(ctx, p.PersonID.String())
	if err != nil {
		return nil, err
	}
	// 応答の型（api.MyData）と同じ形の JSON にしてから読む。形を二重に書かないため
	raw, err := json.Marshal(ex)
	if err != nil {
		return nil, err
	}
	var out api.GetMyData200JSONResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}
