package app

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/ratelimit"
	notifyapp "github.com/fumikun/hr/services/system/internal/notify/app"
	"github.com/fumikun/hr/services/system/internal/retention"
	shiftapp "github.com/fumikun/hr/services/system/internal/shift/app"
	"github.com/google/uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/db"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/lifecycle"
	"github.com/fumikun/hr/libs/go/platform/outbox"
	"github.com/fumikun/hr/libs/go/platform/tx"
	authhttp "github.com/fumikun/hr/libs/go/rp/auth/adapter/in/http"
	"github.com/fumikun/hr/services/system/db/migrations"
	"github.com/fumikun/hr/services/system/internal/api"
	"github.com/fumikun/hr/services/system/internal/authz"
	bcapp "github.com/fumikun/hr/services/system/internal/buddycom/app"
	dirapp "github.com/fumikun/hr/services/system/internal/directory/app"
	subapp "github.com/fumikun/hr/services/system/internal/documents/submission/app"
	filesapp "github.com/fumikun/hr/services/system/internal/files/app"
	idpg "github.com/fumikun/hr/services/system/internal/identity/adapter/out/pg"
	idapp "github.com/fumikun/hr/services/system/internal/identity/app"
	mappg "github.com/fumikun/hr/services/system/internal/mapping/adapter/out/pg"
	secapp "github.com/fumikun/hr/services/system/internal/security/app"
	stagingapp "github.com/fumikun/hr/services/system/internal/stagingaccess/app"
)

// Server は HTTP サーバーと、同じプロセスで動かすワーカー（アウトボックス）をまとめる。
type Server struct {
	Cfg        *config.Config
	Log        *slog.Logger
	Pool       *pgxpool.Pool
	Drain      *lifecycle.Drain
	Dispatcher *outbox.Dispatcher
	Handler    http.Handler
	// Cleanup は期限切れのセッションなどを定期的に消す（ctx が終わるまで動く）
	Cleanup func(ctx context.Context)
	// Workers は定期的な仕事（モバイルオーダーのもう一度の通知など）。ctx が終わるまで動く
	Workers []func(ctx context.Context)
	// OnShutdown は停止の始めに呼ぶ（SSE などの長い要求を閉じ、停止を待たせない）
	OnShutdown func()
	// Files は配信の口のハンドラ（nil なら配信の口は開かない。FILES_PUBLIC_ORIGIN。SPEC-11 11-FR-54）。FilesAddr はその待ち受け先（FILES_ADDR）
	Files     http.Handler
	FilesAddr string
}

// cspOrigins は CSP に足す別オリジン（配信の口と R2。SPEC-11 11-FR-50・54）。設定されたものだけ足す。
func cspOrigins(cfg *config.Config) httpx.CSPOrigins {
	var x httpx.CSPOrigins
	if cfg.FilesEnabled() {
		o := config.OriginOf(cfg.FilesPublicOrigin)
		x.Img, x.Frame = []string{o}, []string{o}
	}
	if cfg.R2Enabled() {
		x.Connect = []string{cfg.R2Endpoint}
	}
	if cfg.EntraEnabled() {
		// Entra に直接つなぐ: ログイン・ログアウトの送り先（authority）は form-action に入れる（connect-src は要らない）
		x.Form = []string{config.OriginOf(cfg.Entra.Authority)}
		return x
	}
	// FedCM は、ページの connect-src で Kosensai ID の config.json・accounts などを読む（SPEC-07）
	if cfg.AccountsIssuer != "" {
		x.Connect = append(x.Connect, config.OriginOf(cfg.AccountsIssuer))
	}
	return x
}

// ProvideAPIHandler は /api/v1 の Go のハンドラ（OpenAPI の生成物）を作る。
func ProvideAPIHandler(s *APIServer, cfg *config.Config, log *slog.Logger, rules OpRules, steps *idapp.Service, rels authz.Resolver) APIHandler {
	mux := http.NewServeMux()
	mws := []api.StrictMiddlewareFunc{AuthzMiddleware(rules, steps, steps, rels, log, cfg.TrustProxy)}
	strict := api.NewStrictHandlerWithOptions(s, mws, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid-request", "the submitted content is invalid", err.Error())
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			if ee, ok := dirapp.ExtraErrorOf(err); ok {
				// 10-FR-21: どの項目が年度の定義に合わないか
				httpx.WriteProblemExt(w, r, http.StatusUnprocessableEntity, "invalid-extra", "the extra fields do not match the schema", "", map[string]any{"fields": ee.Fields})
				return
			}
			if rv, ok := dirapp.RuleViolationOf(err); ok {
				// 10-FR-48: どのルールに、誰が合わないか
				ext := map[string]any{"rule": rv.Rule}
				if rv.PersonID != ([16]byte{}) {
					ext["personId"] = uuid.UUID(rv.PersonID).String()
				}
				httpx.WriteProblemExt(w, r, http.StatusConflict, "rule-violation", "does not meet the registration rules", "", ext)
				return
			}
			var sve *subapp.ValidationError
			if errors.As(err, &sve) {
				// 11-FR-21: どの項目が様式に合わないか（pointer・message・keyword。required は足りない項目ごとに一件）
				fields := sve.Fields
				if fields == nil {
					fields = []subapp.FieldError{}
				}
				httpx.WriteProblemExt(w, r, http.StatusUnprocessableEntity, "invalid-draft", "the draft does not match the form", "", map[string]any{"fields": fields})
				return
			}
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
	// CSRF（同じ origin）の検査は、ProvideServer で付ける（違反報告の受け口だけは別の検査にするため）
	return APIHandler{httpx.Chain(mux,
		httpx.BodyLimitFor(bodyLimitFor(cfg.BodyLimitBytes)),
		httpx.JSONOnly(reportsPath, "/api/v1/files"), // 添付ファイルは中身をそのまま送る（11-FR-50）
		httpx.NoStore(),
	)}
}

// APIHandler は /api/v1 のハンドラ。
type APIHandler struct{ http.Handler }

// ownOrigin は SPA と KOS の origin（AUTH_URL の origin）。
func ownOrigin(cfg *config.Config) string { return config.OriginOf(cfg.AuthURL) }

// importBodyLimitBytes は名簿の取込の本文の上限（19-FR-21: 取込は 10MB）。
const importBodyLimitBytes = 10 << 20

// bodyLimitFor は要求ごとの本文の上限を返す。名簿の取込だけ大きい上限にする。
func bodyLimitFor(def int64) func(r *http.Request) int64 {
	return func(r *http.Request) int64 {
		p := r.URL.Path
		if strings.HasSuffix(p, "/roster-import") || strings.HasSuffix(p, "/roster-import-jobs") || strings.HasSuffix(p, "/roster-import/preview") {
			return importBodyLimitBytes
		}
		// 利用者の CSV の取込は旧 Hono と同じ 4MB（CSV は 1,000,000 文字まで）
		if p == "/api/v1/admin/users/import" {
			return userImportBodyLimitBytes
		}
		// 直接の添付（POST /files）は中身を base64 で送る。20MB の中身は約 27MB になる（11-FR-50）
		if p == "/api/v1/files" {
			return directFileBodyLimitBytes
		}
		return def
	}
}

// userImportBodyLimitBytes は利用者の CSV の取込の本文の上限（旧 Hono の /api/admin/users/import と同じ 4MB）。
const userImportBodyLimitBytes = 4 << 20

// directFileBodyLimitBytes は直接の添付の本文の上限（中身 20MB の base64 と JSON の分）。
const directFileBodyLimitBytes = 28 << 20

// ProvideServer は要求の入口を組み立てる。ミドルウェアの順は SPEC-01 §7。
func ProvideServer(cfg *config.Config, log *slog.Logger, pool *pgxpool.Pool, drain *lifecycle.Drain,
	d *outbox.Dispatcher, apiH APIHandler, sessions SessionMiddleware, store *idpg.Store, reports *secapp.Service, site StaticSite,
	mapHub *mappg.Hub, imports *dirapp.Service, notifySender *notifyapp.Sender, reminders *notifyapp.Reminders, stageAlerts *notifyapp.StageAlerts, announce *notifyapp.Announcements, clk clock.Clock, limiter *ratelimit.Limiter, ret *retention.Job, files *filesapp.Service, submissions *subapp.Service, inbox *notifyapp.Service, audit *AuditChainJob, bc *bcapp.Service, authHTTP *authhttp.Handler, retained *RetainedJob, filesHost *FilesHost, assign *shiftapp.AssignService, mcpH *MCPHTTP, staging *stagingapp.Service) *Server {
	goMux := http.NewServeMux()
	goMux.Handle("GET /healthz", httpx.Healthz())
	goMux.Handle("GET /readyz", httpx.Readyz(readyChecks(pool), drain.Draining))
	// KOS の口の API。CSRF（同じ origin）の検査は、KOS の origin で行う（reports は除く）
	hrAPI := httpx.SameOrigin(ownOrigin(cfg), reportsPath)(apiH)
	goMux.Handle("/api/v1/", hrAPI)
	goMux.Handle("POST "+reportsPath, reportsGuard(apiH))
	for from, to := range VotesRoutes {
		goMux.Handle("GET "+from, rewritePath(hrAPI, to))
	}
	// 遅延の登録（PUT /api/admin/progress/{key}）は、キーを新しい URL に移してから届ける
	goMux.Handle("GET /api/admin/progress", rewritePath(hrAPI, "/api/v1/admin/progress"))
	goMux.Handle("PUT /api/admin/progress/{key}", progressPut(hrAPI))
	// 希望・受付期間・日程・受付設定と組織図（段5・段3）。旧 URL を Go の API の URL に書き換える
	registerLegacyShift(goMux, hrAPI)
	// マップの印・運営データ・変更の通知（16-FR-30〜32）。変更の通知は別のサイトからの要求を受けない
	registerLegacyMap(goMux, hrAPI, ownOrigin(cfg))
	// Buddycom 連携（16-FR-10〜13）。旧 URL を Go の API の URL に書き換える
	registerLegacyBuddycom(goMux, hrAPI)
	// Kosensai ID（accounts）の RP（ログイン・再認証・ログアウト・Back-Channel Logout・アカウントのイベント）
	authHTTP.Register(goMux, httpx.SameOrigin(ownOrigin(cfg)))
	// AI アプリ（MCP）の口（SPEC-24）。OAuth の発見・登録・トークン・/mcp。Cookie は使わない
	mcpH.Register(goMux)
	if site.Site != nil {
		goMux.Handle("/", site) // SPA
	}

	mws := []httpx.Middleware{
		httpx.WithRequestID(),
		httpx.Recover(log),
		httpx.AccessLog(log, 300*time.Millisecond),
		drain.Middleware(),
		httpx.SecurityHeadersWithOrigins(cspOrigins(cfg)),
	}
	if cfg.Compress {
		mws = append(mws, httpx.Compress(httpx.CompressOptions{Skip: noCompressLegacy}))
	}
	mws = append(mws, httpx.Middleware(sessions))
	// レート制限（SPEC-19 19-FR-30）。主体を使うので、セッションの後に置く
	mws = append(mws, RateLimit(limiter, log, rateTrust(cfg)))
	h := httpx.Chain(goMux, mws...)
	cleanup := func(ctx context.Context) {
		// 個人情報の自動消去（19-FR-61）。RETENTION_ENABLED のときだけ、毎日動かす。止まるのは ctx が終わったとき
		retentionDone := make(chan struct{})
		go func() {
			defer close(retentionDone)
			if cfg.RetentionEnabled {
				ret.Daily(ctx)
			}
		}()
		defer func() { <-retentionDone }()
		for {
			if err := store.Cleanup(ctx, time.Now()); err != nil && ctx.Err() == nil {
				log.WarnContext(ctx, "identity: cleanup", "err", err)
			}
			if err := reports.Cleanup(ctx); err != nil && ctx.Err() == nil {
				log.WarnContext(ctx, "security: csp_reports の消去", "err", err)
			}
			rateCleanup(ctx, limiter, log)
			// Kosensai ID からの通知の jti（再送を弾くための記録）は、期限が過ぎたら消す（KOSENSAI_ID_PLAN.md §4）
			if err := store.CleanupJTI(ctx, time.Now()); err != nil && ctx.Err() == nil {
				log.WarnContext(ctx, "identity: rp_received_jti の消去", "err", err)
			}
			// 提出から参照されないまま24時間たった添付を消す（11-FR-56）
			// AI アプリ（MCP）の接続の掃除（期限切れ・取り消しから7日。SPEC-24）
			if err := mcpH.Svc.Cleanup(ctx); err != nil && ctx.Err() == nil {
				log.WarnContext(ctx, "mcp: 接続の消去", "err", err)
			}
			if err := files.CleanupOrphans(ctx); err != nil && ctx.Err() == nil {
				log.WarnContext(ctx, "files: 参照されない添付の消去", "err", err)
			}
			// 出力の行の掃除（7日を過ぎたもの。13-FR-24）
			exportCleanup(ctx, submissions, log)
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Hour):
			}
		}
	}
	workers := []func(context.Context){mapHub.Run, importWorker(imports, log, 2*time.Second), exportWorker(submissions, inbox, log, 2*time.Second), filesPreviewWorker(files, log, 2*time.Second), notifyMailWorker(notifySender, log, 5*time.Second), notifyDailyWorker(reminders, stageAlerts, log, clk), notifyAnnounceWorker(announce, log, 30*time.Second), auditDailyWorker(audit, log, clk)}
	// 自動割り当ての実行の見張り（取り残された実行の掃除と、サーバーを止めるときの後始末。shift_assign.go の runner）
	workers = append(workers, assign.Serve)
	// Kosensai ID へ「まだ使う」人の一覧を送る（ACCOUNTS_ISSUER があるときだけ。03-FR-72）
	if retained != nil {
		workers = append(workers, retainedDailyWorker(retained, log, clk))
	}
	// 添付の中身を R2 から消す（削除の印から30日後。SPEC-19 19-NFR-21）。R2 があるときだけ
	if files.Objects != nil {
		workers = append(workers, filesPurgeDaily(files, log, clk))
	}
	// ステージング環境に入れる人を Cloudflare Access に写す（SPEC-26）。設定があるときだけ
	if len(staging.Groups) > 0 {
		workers = append(workers, stagingAccessWorker(staging, log, time.Minute))
	}
	srv := &Server{Cfg: cfg, Log: log, Pool: pool, Drain: drain, Dispatcher: d, Handler: h, Cleanup: cleanup,
		OnShutdown: mapHub.Close,
		// 変更の通知の LISTEN は、どの台でも動かす（16-FR-31）。止まるのは ctx が終わったとき
		Workers: workers}
	if filesHost != nil {
		// 配信の口（同じプロセスの別の口。FILES_ADDR）。署名された URL だけを受ける（11-FR-54）
		srv.Files = filesHost.Handler
		srv.FilesAddr = cfg.FilesAddr
	}
	return srv
}

// readyChecks は /readyz の確認（DB と未適用のマイグレーション）。
func readyChecks(pool *pgxpool.Pool) map[string]httpx.Check {
	return map[string]httpx.Check{
		"db": func(ctx context.Context) error { return pool.Ping(ctx) },
		"migrations": func(ctx context.Context) error {
			pending, err := db.Pending(ctx, pool, migrations.FS)
			if err == nil && pending {
				return errors.New("pending")
			}
			return err
		},
	}
}

// Run は ctx が終わるまで動き、終わったらグレースフルに止まる（01-FR-16）。
func (s *Server) Run(ctx context.Context) error {
	newHTTPServer := func(addr string, h http.Handler) *http.Server {
		return &http.Server{
			Addr:              addr,
			Handler:           h,
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       120 * time.Second,
			BaseContext:       func(net.Listener) context.Context { return context.WithoutCancel(ctx) },
		}
	}
	srv := newHTTPServer(s.Cfg.Addr, s.Handler)
	servers := []*http.Server{srv}
	if s.Files != nil {
		servers = append(servers, newHTTPServer(s.FilesAddr, s.Files))
	}
	if s.OnShutdown != nil {
		srv.RegisterOnShutdown(s.OnShutdown)
	}
	workCtx, stopWork := context.WithCancel(context.WithoutCancel(ctx))
	// 下のワーカーは人の要求ではないので、RLS を迂回するシステムの印を付ける（09-FR-23）。
	// 対象: アウトボックスの配信（購読者の通知・PDF・集計）、期限切れの掃除、
	// 個人情報の自動消去（retention）、名簿の取込、出力、メール配信、日次の通知と警告、操作履歴の日次検証。
	// どれも主体を持たず、団体のデータ全体を読む・消す必要がある。
	sysCtx := tx.WithSystem(workCtx)
	var wg sync.WaitGroup
	wg.Go(func() { _ = s.Dispatcher.Run(sysCtx) })
	if s.Cleanup != nil {
		wg.Go(func() { s.Cleanup(sysCtx) }) // 期限切れの掃除・個人情報の自動消去（retention も同じ ctx）
	}
	for _, w := range s.Workers {
		wg.Go(func() { w(sysCtx) })
	}

	errc := make(chan error, len(servers))
	for _, hs := range servers {
		go func(hs *http.Server) {
			s.Log.Info("listening", "addr", hs.Addr)
			errc <- hs.ListenAndServe()
		}(hs)
	}
	select {
	case err := <-errc:
		// どちらかの口が止まったら、全体を止める（片方だけ生きている状態にしない）
		for _, hs := range servers {
			_ = hs.Close()
		}
		stopWork()
		wg.Wait()
		return err
	case <-ctx.Done():
	}
	s.Log.Info("shutting down")
	s.Drain.Start()
	sctx, cancel := context.WithTimeout(context.Background(), s.Cfg.ShutdownTimeout)
	defer cancel()
	var err error
	for _, hs := range servers {
		if e := hs.Shutdown(sctx); e != nil && err == nil {
			err = e
		}
	}
	stopWork()
	wg.Wait()
	if errors.Is(err, context.DeadlineExceeded) {
		s.Log.Warn("shutdown: 猶予時間内に終わらなかった要求を打ち切りました")
	}
	return nil
}

// noCompressPrefixes は、秘密の値を本文で返す旧 URL（SPEC-01 §7 の BREACH 対策）。
// /api/v1 の API は OpenAPI の x-no-compress で宣言する。
var noCompressPrefixes = []string{
	"/api/app/buddycom",    // Buddycom のパスワードの表示
	"/api/admin/buddycom/", // 同上（管理者の表示・書き出し）
}

func noCompressLegacy(r *http.Request) bool {
	for _, p := range noCompressPrefixes {
		if strings.HasPrefix(r.URL.Path, p) {
			return true
		}
	}
	return false
}

// progressPut は旧 URL の PUT /api/admin/progress/{key} を、Go の API の URL（/api/v1/admin/progress/{key}）に書き換える。
func progressPut(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r2 := r.Clone(r.Context())
		u := *r.URL
		u.Path = "/api/v1/admin/progress/" + url.PathEscape(r.PathValue("key"))
		u.RawPath = ""
		r2.URL = &u
		next.ServeHTTP(w, r2)
	})
}

// rewritePath は旧 URL の要求を、Go の API の URL に書き換えて処理する（要求の元のパスは変えない複製に対して）。
func rewritePath(next http.Handler, to string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r2 := r.Clone(r.Context())
		u := *r.URL
		u.Path, u.RawPath = to, ""
		r2.URL = &u
		next.ServeHTTP(w, r2)
	})
}
