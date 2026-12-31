package app

import (
	"context"
	"errors"
	"log/slog"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/rp/web"
	"github.com/fumikun/hr/services/system/internal/api"
	idport "github.com/fumikun/hr/services/system/internal/identity/port"
	progressapp "github.com/fumikun/hr/services/system/internal/progress/app"
	progressdomain "github.com/fumikun/hr/services/system/internal/progress/domain"
)

// ProvideProgress は時間割の遅延の取り込みを作る（VOTES_API_URL・VOTES_API_TOKEN を使う。Hono と同じ）。
func ProvideProgress(cfg *config.Config) *progressapp.Service {
	return progressapp.New(cfg.VotesAPIURL, cfg.VotesAPIToken, nil, nil)
}

// ProgressHandler は GET /api/v1/admin/progress と PUT /api/v1/admin/progress/{key}。
// 旧 URL（/api/admin/progress…）は server.go が書き換えて、ここに届ける。エラーの形は旧 Hono と同じ {error: ...}。
type ProgressHandler struct {
	Svc   *progressapp.Service
	Audit auditport.Recorder
	Log   *slog.Logger
}

func (h *ProgressHandler) GetAdminProgress(ctx context.Context, _ api.GetAdminProgressRequestObject) (api.GetAdminProgressResponseObject, error) {
	if w, _ := web.HTTPFrom(ctx); w != nil {
		w.Header().Set("Cache-Control", "no-store")
	}
	if !h.Svc.Enabled() {
		return api.GetAdminProgress502JSONResponse{LegacyErrorJSONResponse: legacyErr("progress_unavailable")}, nil
	}
	p, err := h.Svc.Fetch(ctx)
	if err != nil {
		h.Log.ErrorContext(ctx, "高専祭アプリの遅延情報を取得できませんでした", "err", err)
		return api.GetAdminProgress502JSONResponse{LegacyErrorJSONResponse: legacyErr("progress_unavailable")}, nil
	}
	return api.GetAdminProgress200JSONResponse(progressDTO(p)), nil
}

func (h *ProgressHandler) SetAdminProgressDelay(ctx context.Context, req api.SetAdminProgressDelayRequestObject) (api.SetAdminProgressDelayResponseObject, error) {
	if req.Body == nil {
		return api.SetAdminProgressDelay400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid_delay")}, nil
	}
	minutes := req.Body.DelayMinutes
	if err := progressdomain.CheckDelay(req.Key, minutes); err != nil {
		return api.SetAdminProgressDelay400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid_delay")}, nil
	}
	if !h.Svc.Enabled() {
		return api.SetAdminProgressDelay502JSONResponse{Error: "progress_unavailable"}, nil
	}
	// 変更前の値は記録のための参考。取れなくても変更は止めない
	var before *int
	if p, err := h.Svc.Fetch(ctx); err == nil {
		for _, s := range p.Slots {
			if s.Key == req.Key {
				v := s.DelayMinutes
				before = &v
			}
		}
	}
	if err := h.Svc.SetDelay(ctx, req.Key, minutes); err != nil {
		h.Log.ErrorContext(ctx, "高専祭アプリに遅延を登録できませんでした", "err", err)
		return api.SetAdminProgressDelay502JSONResponse{Error: "progress_unavailable"}, nil
	}
	// 記録の失敗で、反映済みの変更を失敗として返さない（ログには残す）
	h.record(ctx, req.Key, before, minutes)
	return api.SetAdminProgressDelay200JSONResponse{Ok: true}, nil
}

func (h *ProgressHandler) record(ctx context.Context, key string, before *int, after int) {
	e := auditport.Event{
		Action:       "progress.delay.set",
		ResourceKind: "progress",
		ResourceID:   key,
		Result:       "success",
		Changes:      map[string]any{"before": before, "after": after},
	}
	if p := idport.PrincipalFrom(ctx); p != nil {
		e.ActorPersonID, e.ActorSessionID = p.PersonID, p.SessionID
	}
	e.RequestID = httpx.RequestID(ctx)
	if err := h.Audit.Record(ctx, e); err != nil && !errors.Is(err, context.Canceled) {
		h.Log.ErrorContext(ctx, "遅延の変更を操作履歴に記録できませんでした", "err", err)
	}
}

func progressDTO(p *progressapp.Progress) api.Progress {
	out := api.Progress{FetchedAt: p.FetchedAt, Slots: make([]api.ProgressSlot, 0, len(p.Slots))}
	for _, s := range p.Slots {
		out.Slots = append(out.Slots, api.ProgressSlot{
			Key: s.Key, Date: s.Date, DateLabel: s.DateLabel, Venue: s.Venue, Title: s.Title,
			StartTime: s.StartTime, EndTime: s.EndTime, DelayMinutes: s.DelayMinutes,
		})
	}
	return out
}
