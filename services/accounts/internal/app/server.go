package app

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/db"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/lifecycle"
	"github.com/fumikun/hr/libs/go/platform/outbox"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/accounts/db/migrations"
	"github.com/fumikun/hr/services/accounts/internal/api"
	"github.com/fumikun/hr/services/accounts/internal/config"
	"github.com/fumikun/hr/services/accounts/internal/identity/adapter/in/web"
	idapp "github.com/fumikun/hr/services/accounts/internal/identity/app"
	oidcapp "github.com/fumikun/hr/services/accounts/internal/oidc/app"
)

// Server は HTTP サーバーと、同じプロセスで動かすワーカー（アウトボックス・掃除）をまとめる。
type Server struct {
	Cfg        *config.Config
	Log        *slog.Logger
	Pool       *pgxpool.Pool
	Drain      *lifecycle.Drain
	Dispatcher *outbox.Dispatcher
	Handler    http.Handler
	// Cleanup は期限切れのセッション・レート制限の記録などを定期的に消す（ctx が終わるまで動く）
	Cleanup func(ctx context.Context)
	// Workers は同じプロセスで動く定期の仕事（署名鍵の更新・証明書の期限の通知）。ctx が終わるまで動く
	Workers []func(ctx context.Context)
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
	workCtx, stopWork := context.WithCancel(context.WithoutCancel(ctx))
	// 下のワーカーは人の要求ではないので、システムの印を付ける（09-FR-23。Kosensai ID はまだ RLS を使わない）
	sysCtx := tx.WithSystem(workCtx)
	var wg sync.WaitGroup
	wg.Go(func() { _ = s.Dispatcher.Run(sysCtx) })
	if s.Cleanup != nil {
		wg.Go(func() { s.Cleanup(sysCtx) })
	}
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

// buildHandler は要求の入口を組み立てる。ミドルウェアの順は SPEC-01 §7（KOS と同じ）。
// routes は OIDC・SAML の経路（OpenID Connect の口と SAML の口）を登録する。
func buildHandler(cfg *config.Config, log *slog.Logger, pool *pgxpool.Pool, drain *lifecycle.Drain,
	apiH, internalH http.Handler, sessions func(http.Handler) http.Handler, limiterMW httpx.Middleware,
	routes func(mux *http.ServeMux)) http.Handler {
	root := http.NewServeMux()
	root.Handle("GET /healthz", httpx.Healthz())
	root.Handle("GET /readyz", httpx.Readyz(map[string]httpx.Check{
		"db": func(ctx context.Context) error { return pool.Ping(ctx) },
		"migrations": func(ctx context.Context) error {
			pending, err := db.Pending(ctx, pool, migrations.FS)
			if err == nil && pending {
				return errors.New("pending")
			}
			return err
		},
	}, drain.Draining))
	root.Handle("/api/v1/", apiH)
	// サービスどうしの呼び出し（bearer の token。同じ Origin の検査は受けない）。/api/v1/ より具体的なので先に当たる
	root.Handle("/api/v1/internal/", internalH)
	if routes != nil {
		routes(root)
	}
	mws := []httpx.Middleware{
		httpx.WithRequestID(),
		httpx.Recover(log),
		httpx.AccessLog(log, 300*time.Millisecond),
		drain.Middleware(),
		httpx.SecurityHeaders(),
	}
	if cfg.Compress {
		mws = append(mws, httpx.Compress(httpx.CompressOptions{}))
	}
	mws = append(mws, httpx.Middleware(sessions))
	// 応答の Set-Login（ログイン・ログアウトの状態。SPEC-07 07-FR-09）。セッションの Cookie の変化から決める
	mws = append(mws, httpx.Middleware(web.SetLogin(web.Cookies{Secure: cfg.SecureCookies()}.SessionName())))
	// 別サイトからの要求でセッションを使う経路（SameSite=None の Cookie で届く）を止める（SPEC-07 07-FR-11）
	mws = append(mws, refuseCrossSite)
	// レート制限は主体を使うので、セッションの後に置く
	mws = append(mws, limiterMW)
	return httpx.Chain(root, mws...)
}

// newAPIHandler は /api/v1 の OpenAPI の生成物を組み立てる（認可の中間層・応答の変換・本文の上限・同じ Origin の検査）。
// 返すのは人の口（/api/v1/。同じ Origin の検査あり）と、サービスの口（/api/v1/internal/。bearer の検査あり）。
func newAPIHandler(cfg *config.Config, log *slog.Logger, apiS *APIServer, rules OpRules, steps *idapp.Service,
	oidcSvc *oidcapp.Service) (public, internal http.Handler) {
	mux := http.NewServeMux()
	mws := []api.StrictMiddlewareFunc{AuthzMiddleware(rules, steps, log)}
	strict := api.NewStrictHandlerWithOptions(apiS, mws, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid-request", "the submitted content is invalid", err.Error())
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			if st, typ, title, ok := problemOf(err); ok {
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
	public = httpx.Chain(mux,
		httpx.BodyLimitFor(bodyLimitFor(cfg.BodyLimitBytes)),
		httpx.SameOrigin(cfg.IDOrigin()),
		httpx.JSONOnly(),
		httpx.NoStore(),
	)
	internal = httpx.Chain(mux,
		httpx.BodyLimitFor(bodyLimitFor(cfg.BodyLimitBytes)),
		httpx.JSONOnly(),
		httpx.NoStore(),
		func(next http.Handler) http.Handler { return serviceAuth(oidcSvc, next) },
	)
	return public, internal
}

// bodyLimitFor は要求ごとの本文の上限を返す（Kosensai ID の要求はすべて小さい）。
func bodyLimitFor(def int64) func(r *http.Request) int64 {
	return func(r *http.Request) int64 { return def }
}
