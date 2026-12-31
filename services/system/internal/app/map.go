package app

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/api"
	"github.com/fumikun/hr/services/system/internal/identity/port"
	mappg "github.com/fumikun/hr/services/system/internal/mapping/adapter/out/pg"
	mapapp "github.com/fumikun/hr/services/system/internal/mapping/app"
	"github.com/fumikun/hr/services/system/internal/mapping/domain"
)

// マップの印・運営データ・変更の通知の API（旧 Hono の map の routes.ts の写し。16-FR-30〜32）。
// 旧 URL は legacy_map.go が /api/v1 に書き換えて、ここに届ける。エラーの形は旧 Hono と同じ {error: ...}。

// mapOps は運営データ（警備・車両・設営の日程）。旧 Hono の ops.json と同じ中身（TestMapOpsMatchHono で確かめる）。
//
//go:embed map_ops.json
var mapOpsJSON []byte

// mapPing は接続を保つための ping の間隔（Traefik などに切られないように。旧 Hono と同じ 25 秒）。
var mapPing = 25 * time.Second

// ProvideMap はマップの印の Provider。
func ProvideMap(r *tx.PgxRunner, rec auditport.Recorder) *mapapp.Service {
	return &mapapp.Service{Store: mappg.NewStore(r), Runner: r, Audit: rec}
}

// ProvideMapHub は変更の通知の Hub。止めるときは購読をすべて外す。
func ProvideMapHub(pool *pgxpool.Pool, log *slog.Logger) (*mappg.Hub, func()) {
	h := &mappg.Hub{Pool: pool, Log: log}
	return h, h.Close
}

// MapHandler はマップの印・運営データ・変更の通知の API。
type MapHandler struct {
	Svc *mapapp.Service
	Hub *mappg.Hub
	Aff *Affiliation
}

// mapActor は操作している人。旧の人がいなければ ok=false（旧 Hono の 401）。
func mapActor(ctx context.Context) (mapapp.Actor, bool) {
	uid, ok := legacyUserID(ctx)
	if !ok {
		return mapapp.Actor{}, false
	}
	a := mapapp.Actor{LegacyID: uid, RequestID: httpx.RequestID(ctx)}
	if p := port.PrincipalFrom(ctx); p != nil {
		a.Person, a.Session = p.PersonID, p.SessionID
	}
	return a, true
}

// mapInputOf は本文を印の入力にする。必須の項目がなければ ok=false（旧 zod の検査）。
func mapInputOf(b *api.MapMarkerInput) (domain.Input, bool) {
	if b == nil || b.Kind == nil || b.Label == nil || b.Lng == nil || b.Lat == nil {
		return domain.Input{}, false
	}
	return domain.Input{Kind: *b.Kind, Label: *b.Label, Lng: *b.Lng, Lat: *b.Lat,
		BuildingID: b.BuildingId, Level: b.Level, Color: b.Color, PostID: b.PostId}, true
}

func mapMarkerDTO(m domain.Marker) api.MapMarker {
	return api.MapMarker{Id: m.ID, Kind: m.Input.Kind, Label: m.Input.Label, Lng: m.Input.Lng, Lat: m.Input.Lat,
		BuildingId: m.Input.BuildingID, Level: m.Input.Level, Color: m.Input.Color, PostId: m.Input.PostID, UpdatedAt: m.UpdatedAt}
}

// mapErr は印の操作の失敗を旧 Hono の応答の code と状態に直す。知らない失敗は ok=false（そのまま 500）。
func mapErr(err error) (code string, status int, ok bool) {
	switch {
	case errors.Is(err, domain.ErrInvalid):
		return "invalid", http.StatusBadRequest, true
	case errors.Is(err, mapapp.ErrUnknownPost):
		return "unknown_post", http.StatusBadRequest, true
	case errors.Is(err, mapapp.ErrNotFound):
		return "not_found", http.StatusNotFound, true
	}
	return "", 0, false
}

func (h *MapHandler) ListMapMarkers(ctx context.Context, _ api.ListMapMarkersRequestObject) (api.ListMapMarkersResponseObject, error) {
	list, err := h.Svc.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make(api.ListMapMarkers200JSONResponse, 0, len(list))
	for _, m := range list {
		out = append(out, mapMarkerDTO(m))
	}
	return out, nil
}

func (h *MapHandler) CreateMapMarker(ctx context.Context, req api.CreateMapMarkerRequestObject) (api.CreateMapMarkerResponseObject, error) {
	a, ok := mapActor(ctx)
	if !ok {
		unauthorizedLegacy(ctx)
		return nil, nil
	}
	in, ok := mapInputOf(req.Body)
	if !ok {
		return api.CreateMapMarker400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	m, err := h.Svc.Create(ctx, a, in)
	if code, _, ok := mapErr(err); ok {
		return api.CreateMapMarker400JSONResponse{LegacyErrorJSONResponse: legacyErr(code)}, nil
	}
	if err != nil {
		return nil, err
	}
	return api.CreateMapMarker201JSONResponse(mapMarkerDTO(m)), nil
}

func (h *MapHandler) UpdateMapMarker(ctx context.Context, req api.UpdateMapMarkerRequestObject) (api.UpdateMapMarkerResponseObject, error) {
	a, ok := mapActor(ctx)
	if !ok {
		unauthorizedLegacy(ctx)
		return nil, nil
	}
	id, ok := shiftID(req.Id)
	if !ok {
		return api.UpdateMapMarker404JSONResponse{Error: "not_found"}, nil
	}
	in, ok := mapInputOf(req.Body)
	if !ok {
		return api.UpdateMapMarker400JSONResponse{LegacyErrorJSONResponse: legacyErr("invalid")}, nil
	}
	m, err := h.Svc.Update(ctx, a, id, in)
	if code, status, ok := mapErr(err); ok {
		if status == http.StatusNotFound {
			return api.UpdateMapMarker404JSONResponse{Error: code}, nil
		}
		return api.UpdateMapMarker400JSONResponse{LegacyErrorJSONResponse: legacyErr(code)}, nil
	}
	if err != nil {
		return nil, err
	}
	return api.UpdateMapMarker200JSONResponse(mapMarkerDTO(m)), nil
}

func (h *MapHandler) DeleteMapMarker(ctx context.Context, req api.DeleteMapMarkerRequestObject) (api.DeleteMapMarkerResponseObject, error) {
	a, ok := mapActor(ctx)
	if !ok {
		unauthorizedLegacy(ctx)
		return nil, nil
	}
	id, ok := shiftID(req.Id)
	if !ok {
		return api.DeleteMapMarker404JSONResponse{LegacyErrorJSONResponse: legacyErr("not_found")}, nil
	}
	err := h.Svc.Delete(ctx, a, id)
	if _, status, ok := mapErr(err); ok && status == http.StatusNotFound {
		return api.DeleteMapMarker404JSONResponse{LegacyErrorJSONResponse: legacyErr("not_found")}, nil
	}
	if err != nil {
		return nil, err
	}
	return api.DeleteMapMarker200JSONResponse{Ok: true}, nil
}

// GetMapOps は運営データ。公開の JS に入れず、ログインした人にだけ返す（応答は NoStore が保存させない）。
func (h *MapHandler) GetMapOps(ctx context.Context, _ api.GetMapOpsRequestObject) (api.GetMapOpsResponseObject, error) {
	if ok, err := h.Aff.allow(ctx); err != nil || !ok {
		return nil, err
	}
	var v map[string]any
	if err := json.Unmarshal(mapOpsJSON, &v); err != nil {
		return nil, fmt.Errorf("mapping: ops.json: %w", err)
	}
	return api.GetMapOps200JSONResponse(v), nil
}

// mapUserKey は接続の上限を数える人（旧 Hono は旧の人の ID で数えていた）。
func mapUserKey(ctx context.Context) (uuid.UUID, bool) {
	p := port.PrincipalFrom(ctx)
	if p == nil {
		return uuid.Nil, false
	}
	return p.PersonID, true
}

// mapStream は変更の通知の SSE の応答。ready を送ってから、変更のたびに markers を送る。
type mapStream struct {
	ctx context.Context
	hub *mappg.Hub
	sub *mappg.Sub
}

func (s mapStream) VisitStreamMapEventsResponse(w http.ResponseWriter) error {
	defer s.hub.Unsubscribe(s.sub)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	if _, err := fmt.Fprint(w, "event: ready\ndata: 1\n\n"); err != nil {
		return nil
	}
	if rc.Flush() != nil {
		return nil
	}
	tick := time.NewTicker(mapPing)
	defer tick.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return nil
		case <-s.sub.Gone:
			return nil
		case <-s.sub.C:
			if _, err := fmt.Fprint(w, "event: markers\ndata: 1\n\n"); err != nil {
				return nil
			}
		case <-tick.C:
			if _, err := fmt.Fprint(w, "event: ping\ndata: 1\n\n"); err != nil {
				return nil
			}
		}
		if rc.Flush() != nil {
			return nil
		}
	}
}

func (h *MapHandler) StreamMapEvents(ctx context.Context, _ api.StreamMapEventsRequestObject) (api.StreamMapEventsResponseObject, error) {
	person, ok := mapUserKey(ctx)
	if !ok {
		unauthorizedLegacy(ctx)
		return nil, nil
	}
	sub, err := h.Hub.Subscribe(person)
	if errors.Is(err, mappg.ErrTooMany) {
		return api.StreamMapEvents429JSONResponse{LegacyErrorJSONResponse: legacyErr("too_many_connections")}, nil
	}
	if err != nil {
		return nil, err
	}
	return mapStream{ctx: ctx, hub: h.Hub, sub: sub}, nil
}
