// Package app は POS（模擬店のレジ。SPEC-21）のサーバーの組み立て役。
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	auditpg "github.com/fumikun/hr/libs/go/audit/adapter/out/pg"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/db"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/lifecycle"
	"github.com/fumikun/hr/libs/go/platform/outbox"
	"github.com/fumikun/hr/libs/go/platform/ratelimit"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/libs/go/rp/sessions"
	sessionpg "github.com/fumikun/hr/libs/go/rp/sessions/pg"
	"github.com/fumikun/hr/services/pos/internal/api"
	"github.com/fumikun/hr/services/pos/internal/config"
	pospg "github.com/fumikun/hr/services/pos/internal/pos/adapter/out/pg"
	posapp "github.com/fumikun/hr/services/pos/internal/pos/app"
)

// topicPrefix は、このプロセスが配るイベントのトピックの頭。outbox の表は KOS と共用で、KOS はこれ以外を配る。
const topicPrefix = "pos."

// requiredMigration は、POS が要る DB の移行の番号。移行は services/system が持ち、`hr migrate up` で適用する（POS は適用しない）。
// 新しい移行の表や列を POS が使うときは、ここを上げる。
const requiredMigration = 106

// Server は HTTP サーバーと、同じプロセスで動かすワーカーをまとめる。
type Server struct {
	Cfg        *config.Config
	Log        *slog.Logger
	Pool       *pgxpool.Pool
	Drain      *lifecycle.Drain
	Dispatcher *outbox.Dispatcher
	Handler    http.Handler
	// Workers は定期的な仕事（もう一度の通知・画面の更新のイベントの消去）。ctx が終わるまで動く
	Workers []func(ctx context.Context)
	// OnShutdown は停止の始めに呼ぶ（SSE などの長い要求を閉じ、停止を待たせない）
	OnShutdown func()
}

// Build は設定から Server を組み立てる。戻り値の関数で後片付けをする。
func Build(ctx context.Context, cfg *config.Config, log *slog.Logger) (*Server, func(), error) {
	// DB_APP_ROLE があれば、その役割に切り替えて RLS を効かせる（KOS と同じ）
	pool, err := db.OpenRole(ctx, cfg.DatabaseURL, cfg.DBAppRole)
	if err != nil {
		return nil, nil, err
	}
	srv, err := build(cfg, log, pool)
	if err != nil {
		pool.Close()
		return nil, nil, err
	}
	return srv, func() { srv.OnShutdown(); pool.Close() }, nil
}

func build(cfg *config.Config, log *slog.Logger, pool *pgxpool.Pool) (*Server, error) {
	r, c, ids := tx.NewRunner(pool), clock.System{}, idgen.V7{}
	rec := auditpg.NewRecorder(r, c, ids)
	sessStore := sessionpg.NewStore(r)
	ident := &sessions.Service{Store: sessStore, Runner: r, Clock: c, IDs: ids, Audit: rec, Log: log}
	ob := outbox.NewStore(ids, c)

	push, err := newPOSPush(cfg.WebPushKey, cfg.WebPushSubject)
	if err != nil {
		return nil, fmt.Errorf("WEBPUSH_VAPID_PRIVATE_KEY: %w", err)
	}
	st, ledger := pospg.NewStore(r), pospg.Ledger{R: r}
	svc := &posapp.Service{Store: st, Mobile: st, Runner: r, Clock: c, IDs: ids, Audit: rec, Events: &pospg.Events{R: r},
		Push: push, Outbox: ob, Notice: ledger, Inbox: noticeOutbox{ob: ob, origin: cfg.PublicOrigin}, Participations: ledger}
	hub := &pospg.Hub{Pool: pool, Log: log}

	rules, err := loadOpRules()
	if err != nil {
		return nil, err
	}
	site, err := loadStatic(cfg)
	if err != nil {
		return nil, err
	}
	drain := &lifecycle.Drain{}
	limiter := &ratelimit.Limiter{R: r, Now: c.Now}
	apiH := apiHandler(cfg, log, &POSHandler{Svc: svc, Hub: hub, Cfg: cfg, Ident: ident}, rules, ident)
	h, err := buildHandler(cfg, log, pool, drain, apiH, ident, sessStore, r, c, limiter, site)
	if err != nil {
		return nil, err
	}
	d := outbox.NewDispatcher(r, c, log, posReadySubscriber{svc: svc}, suspendedSubscriber{svc: svc}).WithTopicScope(topicPrefix, "")
	return &Server{Cfg: cfg, Log: log, Pool: pool, Drain: drain, Dispatcher: d, Handler: h, OnShutdown: hub.Close,
		Workers: []func(context.Context){posReminders(svc, log, 30*time.Second), eventsCleanup(svc, log, time.Hour)}}, nil
}

// apiHandler は /api/v1/pos の OpenAPI の生成物を組み立てる（認可・応答の変換・本文の上限）。
// CSRF（同じ origin）の検査は、口の組み立て（buildHandler）で付ける。
func apiHandler(cfg *config.Config, log *slog.Logger, h *POSHandler, rules OpRules, steps *sessions.Service) http.Handler {
	mux := http.NewServeMux()
	mws := []api.StrictMiddlewareFunc{AuthzMiddleware(rules, steps, posDeviceAuth{svc: h.Svc, secure: cfg.SecureCookies()})}
	strict := api.NewStrictHandlerWithOptions(h, mws, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid-request", "the submitted content is invalid", err.Error())
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			writePOSStepUp(w, err)
			if st, typ, title, ok := posProblem(err); ok {
				httpx.WriteProblem(w, r, st, typ, title, "")
				return
			}
			log.ErrorContext(r.Context(), "api", "err", err, "request_id", httpx.RequestID(r.Context()))
			httpx.WriteProblem(w, r, http.StatusInternalServerError, "internal", "something went wrong on the server", "")
		},
	})
	api.HandlerWithOptions(strict, api.StdHTTPServerOptions{BaseURL: "/api/v1", BaseRouter: mux})
	mux.HandleFunc("/api/v1/", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteProblem(w, r, http.StatusNotFound, "not-found", "not found", "")
	})
	return httpx.Chain(mux,
		httpx.BodyLimitFor(func(*http.Request) int64 { return cfg.BodyLimitBytes }),
		httpx.JSONOnly(),
		httpx.NoStore(),
	)
}

var _ api.StrictServerInterface = (*POSHandler)(nil)

// eventsCleanup は古い pos_event（SSE の再送のための記録）を定期的に消す。ctx が終わるまで動く。
// 共用の表（session・pre_session・rate_limit・rp_received_jti）の期限切れは、KOS が消す。
func eventsCleanup(svc *posapp.Service, log *slog.Logger, every time.Duration) func(ctx context.Context) {
	return func(ctx context.Context) {
		for {
			if err := svc.CleanupEvents(ctx); err != nil && ctx.Err() == nil {
				log.WarnContext(ctx, "pos: pos_event の消去", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(every):
			}
		}
	}
}

// CheckSchema は、DB の移行が POS の要る番号まで適用済みかを確かめる（起動と /readyz）。
func CheckSchema(ctx context.Context, pool *pgxpool.Pool) error {
	var v int64
	if err := pool.QueryRow(ctx, `SELECT COALESCE(max(version_id), 0) FROM goose_db_version WHERE is_applied`).Scan(&v); err != nil {
		return err
	}
	if v < requiredMigration {
		return fmt.Errorf("database schema is at %d but the POS needs %d; run `hr migrate up` (services/system)", v, requiredMigration)
	}
	return nil
}

// readyChecks は /readyz の確認（DB と、要る移行が適用済みか）。
func readyChecks(pool *pgxpool.Pool) map[string]httpx.Check {
	return map[string]httpx.Check{
		"db":         func(ctx context.Context) error { return pool.Ping(ctx) },
		"migrations": func(ctx context.Context) error { return CheckSchema(ctx, pool) },
	}
}

// Run は ctx が終わるまで動き、終わったらグレースフルに止まる（01-FR-16）。
func (s *Server) Run(ctx context.Context) error {
	srv := &http.Server{
		Addr:              s.Cfg.Addr,
		Handler:           s.Handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return context.WithoutCancel(ctx) },
	}
	srv.RegisterOnShutdown(s.OnShutdown)
	workCtx, stopWork := context.WithCancel(context.WithoutCancel(ctx))
	// 下のワーカーは人の要求ではないので、RLS を迂回するシステムの印を付ける（09-FR-23）
	sysCtx := tx.WithSystem(workCtx)
	var wg sync.WaitGroup
	wg.Go(func() { _ = s.Dispatcher.Run(sysCtx) })
	for _, w := range s.Workers {
		wg.Go(func() { w(sysCtx) })
	}
	errc := make(chan error, 1)
	go func() {
		s.Log.Info("listening", "addr", s.Cfg.Addr)
		errc <- srv.ListenAndServe()
	}()
	select {
	case err := <-errc:
		stopWork()
		wg.Wait()
		return err
	case <-ctx.Done():
	}
	s.Log.Info("shutting down")
	s.Drain.Start()
	sctx, cancel := context.WithTimeout(context.Background(), s.Cfg.ShutdownTimeout)
	defer cancel()
	err := srv.Shutdown(sctx)
	stopWork()
	wg.Wait()
	if errors.Is(err, context.DeadlineExceeded) {
		s.Log.Warn("shutdown: 猶予時間内に終わらなかった要求を打ち切りました")
	}
	return nil
}
