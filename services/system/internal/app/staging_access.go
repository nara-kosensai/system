package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/google/wire"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/api"
	"github.com/fumikun/hr/services/system/internal/identity/port"
	"github.com/fumikun/hr/services/system/internal/stagingaccess/adapter/out/cloudflare"
	stagingpg "github.com/fumikun/hr/services/system/internal/stagingaccess/adapter/out/pg"
	stagingapp "github.com/fumikun/hr/services/system/internal/stagingaccess/app"
	stagingdomain "github.com/fumikun/hr/services/system/internal/stagingaccess/domain"
)

// StagingAccessSet はステージング環境に入れる人の Provider（SPEC-26）。
var StagingAccessSet = wire.NewSet(ProvideStagingAccess, wire.Struct(new(StagingAccessHandler), "*"))

// StagingAccessHandler はステージング環境に入れる人の口（/api/v1/staging-access）。
type StagingAccessHandler struct {
	Svc *stagingapp.Service
	Cfg *config.Config
}

// ProvideStagingAccess はユースケースを組み立てる。設定がなければグループは空（何も写さない）。
func ProvideStagingAccess(r *tx.PgxRunner, c clock.Clock, ids idgen.Generator, rec auditport.Recorder, log *slog.Logger, cfg *config.Config) (*stagingapp.Service, error) {
	svc := &stagingapp.Service{Store: &stagingpg.Store{R: r}, Runner: r, Clock: c, IDs: ids, Audit: rec, Log: log,
		Access: cloudflare.New(cfg.CloudflareAPIURL, cfg.CloudflareAccountID, cfg.CloudflareAccessToken)}
	for _, g := range cfg.StagingAccessGroups {
		id, err := uuid.Parse(g.ID)
		if err != nil {
			return nil, err
		}
		svc.Groups = append(svc.Groups, stagingapp.Group{ID: id, Name: g.Name})
	}
	return svc, nil
}

// stagingAccessWorker は、停止・退会・メールの変更と、前に失敗した反映を、1分ごとに確かめて写す。
func stagingAccessWorker(svc *stagingapp.Service, log *slog.Logger, every time.Duration) func(context.Context) {
	return func(ctx context.Context) {
		for {
			if err := svc.SyncAll(ctx); err != nil && ctx.Err() == nil {
				log.ErrorContext(ctx, "stagingaccess: 反映", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(every):
			}
		}
	}
}

func stagingAccessProblem(err error) (status int, typ, title string, ok bool) {
	switch {
	case errors.Is(err, stagingdomain.ErrNotFound):
		return http.StatusNotFound, "not-found", "not found", true
	case errors.Is(err, stagingdomain.ErrPersonInactive):
		return http.StatusConflict, "person-inactive", "the person is suspended or no longer active", true
	case errors.Is(err, stagingdomain.ErrFull):
		return http.StatusConflict, "group-full", "the group is full", true
	case errors.Is(err, stagingdomain.ErrPersonExists):
		return http.StatusConflict, "person-exists", "a person with this email is already in KOS", true
	case errors.Is(err, stagingdomain.ErrInvalidGuest):
		return http.StatusUnprocessableEntity, "invalid-guest", "the name or email is invalid", true
	}
	return 0, "", "", false
}

func stagingGroupOf(v stagingapp.GroupView) api.StagingAccessGroup {
	g := api.StagingAccessGroup{Id: v.ID, Name: v.Name, SyncedAt: v.State.SyncedAt, Members: make([]api.StagingAccessMember, 0, len(v.Members))}
	if v.State.Error != "" {
		e := api.StagingAccessGroupSyncError(v.State.Error)
		g.SyncError = &e
	}
	for _, m := range v.Members {
		g.Members = append(g.Members, api.StagingAccessMember{PersonId: m.PersonID, DisplayName: m.Name, Email: m.Email, Active: m.Active, AddedAt: m.AddedAt})
	}
	g.Guests = make([]api.StagingAccessGuest, 0, len(v.Guests))
	for _, x := range v.Guests {
		g.Guests = append(g.Guests, api.StagingAccessGuest{Id: x.ID, Name: x.Name, Email: x.Email, Active: x.Active, AddedAt: x.AddedAt})
	}
	return g
}

func (h *StagingAccessHandler) ListStagingAccess(ctx context.Context, _ api.ListStagingAccessRequestObject) (api.ListStagingAccessResponseObject, error) {
	vs, err := h.Svc.List(ctx)
	if err != nil {
		return nil, err
	}
	out := api.ListStagingAccess200JSONResponse{Groups: make([]api.StagingAccessGroup, 0, len(vs))}
	for _, v := range vs {
		out.Groups = append(out.Groups, stagingGroupOf(v))
	}
	return out, nil
}

func (h *StagingAccessHandler) AddStagingAccessMember(ctx context.Context, req api.AddStagingAccessMemberRequestObject) (api.AddStagingAccessMemberResponseObject, error) {
	v, err := h.Svc.Add(ctx, port.PrincipalFrom(ctx), req.Id, req.PersonId, mcpMeta(ctx, h.Cfg.TrustProxy))
	if err != nil {
		return nil, err
	}
	return api.AddStagingAccessMember200JSONResponse(stagingGroupOf(v)), nil
}

func (h *StagingAccessHandler) RemoveStagingAccessMember(ctx context.Context, req api.RemoveStagingAccessMemberRequestObject) (api.RemoveStagingAccessMemberResponseObject, error) {
	v, err := h.Svc.Remove(ctx, port.PrincipalFrom(ctx), req.Id, req.PersonId, mcpMeta(ctx, h.Cfg.TrustProxy))
	if err != nil {
		return nil, err
	}
	return api.RemoveStagingAccessMember200JSONResponse(stagingGroupOf(v)), nil
}

func (h *StagingAccessHandler) SyncStagingAccess(ctx context.Context, req api.SyncStagingAccessRequestObject) (api.SyncStagingAccessResponseObject, error) {
	v, err := h.Svc.Resync(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return api.SyncStagingAccess200JSONResponse(stagingGroupOf(v)), nil
}

func (h *StagingAccessHandler) AddStagingAccessGuest(ctx context.Context, req api.AddStagingAccessGuestRequestObject) (api.AddStagingAccessGuestResponseObject, error) {
	if req.Body == nil {
		return nil, stagingdomain.ErrInvalidGuest
	}
	v, err := h.Svc.AddGuest(ctx, port.PrincipalFrom(ctx), req.Id, req.Body.Name, req.Body.Email, mcpMeta(ctx, h.Cfg.TrustProxy))
	if err != nil {
		return nil, err
	}
	return api.AddStagingAccessGuest200JSONResponse(stagingGroupOf(v)), nil
}

func (h *StagingAccessHandler) RemoveStagingAccessGuest(ctx context.Context, req api.RemoveStagingAccessGuestRequestObject) (api.RemoveStagingAccessGuestResponseObject, error) {
	v, err := h.Svc.RemoveGuest(ctx, port.PrincipalFrom(ctx), req.Id, req.GuestId, mcpMeta(ctx, h.Cfg.TrustProxy))
	if err != nil {
		return nil, err
	}
	return api.RemoveStagingAccessGuest200JSONResponse(stagingGroupOf(v)), nil
}
