package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/services/system/internal/api"
	subapp "github.com/fumikun/hr/services/system/internal/documents/submission/app"
	notifyapp "github.com/fumikun/hr/services/system/internal/notify/app"
	notifydomain "github.com/fumikun/hr/services/system/internal/notify/domain"
)

// 出力（SPEC-13 13-FR-20・23・24）の HTTP と、作るワーカー。SubmissionHandler の一部。
// 認可はサービスで確かめる（依頼した人だけ。スタッフの確かめは依頼のとき）。

// CreateExport は出力を依頼する（202）。
func (h *SubmissionHandler) CreateExport(ctx context.Context, req api.CreateExportRequestObject) (api.CreateExportResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, subapp.ErrExportRequest
	}
	in := subapp.ExportRequest{Kind: string(req.Body.Kind), FiscalYearID: req.Body.FiscalYearId, RequirementID: req.Body.RequirementId}
	if req.Body.ParticipationKind != nil {
		in.ParticipationKind = string(*req.Body.ParticipationKind)
	}
	e, err := h.Svc.RequestExport(ctx, v, in)
	if err != nil {
		return nil, err
	}
	return api.CreateExport202JSONResponse(api.ExportAccepted{Id: e.ID, State: api.ExportAcceptedState(e.State)}), nil
}

// GetExport は出力の状態を返す（依頼した人だけ）。
func (h *SubmissionHandler) GetExport(ctx context.Context, req api.GetExportRequestObject) (api.GetExportResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	e, err := h.Svc.ExportOf(ctx, v, req.Id)
	if err != nil {
		return nil, err
	}
	out := api.ExportStatus{Id: e.ID, Kind: api.ExportStatusKind(e.Kind), State: api.ExportStatusState(e.State),
		CreatedAt: e.CreatedAt, ExpiresAt: e.ExpiresAt, FinishedAt: e.FinishedAt}
	if e.Error != "" {
		msg := e.Error
		out.Error = &msg
	}
	if e.State == subapp.ExportDone {
		name := e.Name
		out.Name = &name
		url := exportURL(e.ID)
		out.DownloadUrl = &url
	}
	return api.GetExport200JSONResponse(out), nil
}

// exportURL は取り出す先の URL（受信箱の項目の link と同じ）。
func exportURL(id uuid.UUID) string { return "/api/v1/exports/" + id.String() + "/content" }

// GetExportContent は作り終えた出力の中身を返す（依頼した人だけ。24時間まで。13-FR-24）。
func (h *SubmissionHandler) GetExportContent(ctx context.Context, req api.GetExportContentRequestObject) (api.GetExportContentResponseObject, error) {
	v, err := viewerOf(ctx)
	if err != nil {
		return nil, err
	}
	e, err := h.Svc.ExportContent(ctx, v, req.Id)
	if err != nil {
		return nil, err
	}
	return exportResponse{name: e.Name, ctype: e.ContentType, data: e.Data}, nil
}

// exportResponse は出力の中身の応答（添付として返し、nosniff と no-store をつける）。
type exportResponse struct {
	name, ctype string
	data        []byte
}

func (r exportResponse) VisitGetExportContentResponse(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", r.ctype)
	w.Header().Set("Content-Disposition", httpx.ContentDisposition("attachment", r.name))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(r.data)))
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(r.data)
	return err
}

// exportWorker は出力の待ち行列を一件ずつ作り続ける（サーバーの内部のループ）。
// 作り終えたら依頼した人の受信箱に知らせる（12-FR。失敗のときも知らせる）。
func exportWorker(svc *subapp.Service, inbox *notifyapp.Service, log *slog.Logger, interval time.Duration) func(context.Context) {
	return func(ctx context.Context) {
		for {
			e, did, err := svc.WorkExport(ctx)
			if err != nil && ctx.Err() == nil {
				log.ErrorContext(ctx, "export: work", "err", err)
			}
			if did {
				notifyExport(ctx, inbox, log, e)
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

// notifyExport は作り終えた出力を、依頼した人の受信箱に知らせる。
func notifyExport(ctx context.Context, inbox *notifyapp.Service, log *slog.Logger, e subapp.Export) {
	title := fmt.Sprintf("出力ができました: %s", e.Name)
	if e.State != subapp.ExportDone {
		title = "出力に失敗しました"
	}
	if _, err := inbox.Add(ctx, notifyapp.NewItem{PersonID: e.PersonID, Kind: notifydomain.KindNotice, Title: title,
		Link: "/api/v1/exports/" + e.ID.String(), Source: "documents"}); err != nil && ctx.Err() == nil {
		log.WarnContext(ctx, "export: notify", "err", err)
	}
}

// exportCleanup は期限を過ぎた出力の行を消す（サーバーの定期の掃除から呼ぶ）。
func exportCleanup(ctx context.Context, svc *subapp.Service, log *slog.Logger) {
	if _, err := svc.CleanupExports(ctx); err != nil && ctx.Err() == nil {
		log.WarnContext(ctx, "export: cleanup", "err", err)
	}
}
