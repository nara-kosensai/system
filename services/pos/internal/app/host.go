package app

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/clock"
	platformconfig "github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/lifecycle"
	"github.com/fumikun/hr/libs/go/platform/ratelimit"
	"github.com/fumikun/hr/libs/go/platform/static"
	"github.com/fumikun/hr/libs/go/platform/tx"
	authhttp "github.com/fumikun/hr/libs/go/rp/auth/adapter/in/http"
	authapp "github.com/fumikun/hr/libs/go/rp/auth/app"
	"github.com/fumikun/hr/libs/go/rp/principal"
	"github.com/fumikun/hr/libs/go/rp/session"
	"github.com/fumikun/hr/libs/go/rp/sessions"
	sessionpg "github.com/fumikun/hr/libs/go/rp/sessions/pg"
	"github.com/fumikun/hr/libs/go/rp/web"
	"github.com/fumikun/hr/services/pos/internal/config"
)

// POS の口（SPEC-21 の 21-FR-90〜95）。KOS とは別のプロセス（services/pos）で、POS_ADDR で待ち受ける。
// 口は別の origin（pos.nara-kosensai.com）なので、Cookie・CSRF・CSP は口ごとに閉じる。
// 口に載るもの: /api/v1/pos/*（この口の origin だけを許す）・RP（ログイン・戻り・ログアウト・
// Back-Channel Logout）・SPA（POS_STATIC_DIR）・/healthz・/readyz。KOS の API はない。

// POSStaticSite はビルド済みの POS の SPA。POS_STATIC_DIR がなければ nil（SPA は配らない）。
type POSStaticSite struct{ *static.Site }

// loadStatic は POS_STATIC_DIR の SPA を読む。index.html がなければ起動しない。
func loadStatic(cfg *config.Config) (POSStaticSite, error) {
	if cfg.StaticDir == "" {
		return POSStaticSite{}, nil
	}
	s, err := static.Load(static.Options{Dir: cfg.StaticDir, SiteURL: cfg.PublicOrigin})
	return POSStaticSite{s}, err
}

// posLoginPath と posErrorPage は POS の RP の経路（KOS の /api/v1/auth/login と同じ形）。
// posLoginPage は店舗側のログインの画面（SPA。ログインの入口を選ぶ。FedCM を先に試す）。
const (
	posLoginPath = "/api/v1/auth/login"
	posLoginPage = "/login"
	posErrorPage = "/auth/error"
)

// errPOSUnsupported は、POS の RP では使わない KOS の操作（再認証・招待・アカウントのイベント）に対する応答。
var errPOSUnsupported = errors.New("pos: この操作は POS の RP では使わない")

// posSessions は POS の RP のセッション（realm pos）を、共通のセッション（libs/go/rp/sessions）の操作に写す（auth の Sessions）。
// 人の状態は KOS の人（sub）を見る。POS では人の停止・プロフィールの写しは受けない（KOS のイベントの口だけが受ける）。
type posSessions struct{ ident *sessions.Service }

func (s posSessions) StartOIDCSession(ctx context.Context, person uuid.UUID, l principal.RPLogin, authTime time.Time, m principal.Meta) (string, *principal.Principal, error) {
	return s.ident.StartOIDCSessionIn(ctx, session.RealmPOS, person, l, authTime, m)
}
func (s posSessions) ReauthOIDCSession(ctx context.Context, sid, person uuid.UUID, l principal.RPLogin, authTime time.Time, m principal.Meta) error {
	return s.ident.ReauthOIDCSession(ctx, sid, person, l, authTime, m) // 重い操作の前の再認証（21-FR-92）
}
func (s posSessions) RevokeOIDCSID(ctx context.Context, sid string, m principal.Meta) (int, error) {
	return s.ident.RevokeOIDCSID(ctx, sid, m)
}
func (s posSessions) EndAllSessions(ctx context.Context, person uuid.UUID, m principal.Meta) (int, error) {
	return s.ident.EndRealmSessions(ctx, session.RealmPOS, person, m)
}
func (s posSessions) ApplyAccountStatus(context.Context, uuid.UUID, string, string, principal.Meta) error {
	return errPOSUnsupported
}
func (s posSessions) ApplyAccountProfile(context.Context, uuid.UUID, string, string, []string, principal.Meta) error {
	return errPOSUnsupported
}
func (s posSessions) PersonState(ctx context.Context, person uuid.UUID) (string, bool, error) {
	return s.ident.PersonState(ctx, person)
}
func (s posSessions) SessionHint(ctx context.Context, sid uuid.UUID) (string, error) {
	return s.ident.SessionHint(ctx, sid)
}
func (s posSessions) Logout(ctx context.Context, pr *principal.Principal, m principal.Meta) error {
	return s.ident.Logout(ctx, pr, m)
}

// posCSP は POS の口の CSP（SPEC-21 21-FR-95）。form-action は POS と、ログインの提供元（Kosensai ID の accounts か、
// Microsoft Entra ID の authority）の origin だけ。connect-src は FedCM のためで、Entra のときは要らない（空）。
func posCSP(connectOrigin, formOrigin string) string {
	return strings.Join([]string{
		"default-src 'self'",
		"script-src 'self'",
		"style-src 'self' 'unsafe-inline'", // React の style 属性と、UI ライブラリのインラインの寸法
		"img-src 'self' data: blob:",
		strings.TrimSpace("connect-src 'self' " + connectOrigin), // FedCM はページの connect-src で config.json などを読む（SPEC-07）
		"manifest-src 'self'",
		"worker-src 'self'",
		"object-src 'none'",
		"base-uri 'self'",
		"frame-ancestors 'none'",
		strings.TrimSpace("form-action 'self' " + formOrigin),
	}, "; ")
}

// rpSignIn は RP（Microsoft Entra ID か Kosensai ID）のログインの経路。
type rpSignIn struct{ h *authhttp.Handler }

func (s rpSignIn) register(mux *http.ServeMux, sameOrigin func(http.Handler) http.Handler) {
	s.h.RegisterSignIn(mux, sameOrigin)
}

// buildRP は POS の RP を組み立てる。connectOrigin と formOrigin は、CSP で許すログインの提供元の origin。
func buildRP(cfg *config.Config, log *slog.Logger, ident *sessions.Service, st *sessionpg.Store, r *tx.PgxRunner, c clock.Clock) (h *authhttp.Handler, connectOrigin, formOrigin string, err error) {
	svc := &authapp.Service{
		Sessions: posSessions{ident: ident}, Pre: st, Replay: st, Runner: r, Clock: c, Log: log,
		SiteURL: cfg.PublicOrigin, ClientID: cfg.OIDCClientID,
		Scope: "openid profile email", LoginPage: posErrorPage, HomePage: "/",
	}
	// ログインの提供元: Microsoft Entra ID に直接つなぐか（AUTH_PROVIDER=entra）、Kosensai ID（accounts・既定）
	if cfg.AuthProvider == platformconfig.AuthProviderEntra {
		ent, err := authapp.NewEntra(authapp.NewEntraConfig(cfg.Entra))
		if err != nil {
			return nil, "", "", fmt.Errorf("AUTH_MICROSOFT_ENTRA_ID: %w", err)
		}
		svc.Entra = ent
		svc.Logins = &sessions.Logins{Store: st, Runner: r, Clock: c, Audit: ident.Audit}
		formOrigin = platformconfig.OriginOf(cfg.Entra.Authority)
	} else {
		key, err := authapp.ParseES256PEM(cfg.OIDCKey)
		if err != nil {
			return nil, "", "", fmt.Errorf("POS_OIDC_KEY: %w", err)
		}
		svc.OP = authapp.NewOP(authapp.OPConfig{Issuer: cfg.AccountsIssuer, ClientID: cfg.OIDCClientID, Key: key, KeyID: authapp.KeyID(key)})
		svc.Issuer = cfg.AccountsIssuer
		connectOrigin = platformconfig.OriginOf(cfg.AccountsIssuer)
		formOrigin = connectOrigin
	}
	return &authhttp.Handler{Svc: svc, Cookies: authhttp.Cookies{Secure: cfg.SecureCookies(), Prefix: "pos"}, Log: log,
		Secure: cfg.SecureCookies(), TrustProxy: cfg.TrustProxy}, connectOrigin, formOrigin, nil
}

// buildHandler は POS の口を組み立てる。
// POS_OIDC_KEY がなければ RP は使えない（ログインは 503。起動は止めない。本番は設定の検査で止める）。
func buildHandler(cfg *config.Config, log *slog.Logger, pool *pgxpool.Pool, drain *lifecycle.Drain, apiH http.Handler,
	ident *sessions.Service, st *sessionpg.Store, r *tx.PgxRunner, c clock.Clock, limiter *ratelimit.Limiter, site POSStaticSite) (http.Handler, error) {
	cookies := web.Cookies{Secure: cfg.SecureCookies(), Prefix: "pos"}
	origin := cfg.PublicOrigin
	// ログインの経路: ステージングはテストアカウントを選ぶ画面、ほかは RP（Microsoft Entra ID か Kosensai ID）
	var signIn interface {
		register(mux *http.ServeMux, sameOrigin func(http.Handler) http.Handler)
	}
	var connectOrigin, formOrigin string
	if cfg.DevLoginEnabled() {
		log.Warn("development login is on (staging): anyone who can reach this server can sign in as anyone")
		signIn = &devLogin{ident: ident, runner: r, clock: c, cookies: cookies, trust: cfg.TrustProxy, log: log}
	} else {
		rp, conn, form, err := buildRP(cfg, log, ident, st, r, c)
		if err != nil {
			return nil, err
		}
		signIn, connectOrigin, formOrigin = rpSignIn{rp}, conn, form
	}

	mux := http.NewServeMux()
	mux.Handle("GET /healthz", httpx.Healthz())
	mux.Handle("GET /readyz", httpx.Readyz(readyChecks(pool), drain.Draining))
	signIn.register(mux, httpx.SameOrigin(origin))
	mux.HandleFunc("GET "+posErrorPage, posErrorHandler)
	// POS の API（担当・店長・委員会・来場者・端末）（SPEC-21 §6）
	mux.Handle("/api/v1/pos/", httpx.SameOrigin(origin)(apiH))
	mux.Handle("/api/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteProblem(w, r, http.StatusNotFound, "not-found", "not found", "")
	}))
	mux.Handle("/", posSiteHandler{site: site})

	mws := []httpx.Middleware{
		httpx.WithRequestID(),
		httpx.Recover(log),
		httpx.AccessLog(log, 300*time.Millisecond),
		drain.Middleware(),
		httpx.SecurityHeadersWithCSP(posCSP(connectOrigin, formOrigin)),
	}
	if cfg.Compress {
		mws = append(mws, httpx.Compress(httpx.CompressOptions{}))
	}
	mws = append(mws, posSession(ident, cookies, log), RateLimit(limiter, log, cfg.TrustProxy))
	return httpx.Chain(mux, mws...), nil
}

// posSession は POS の口の Cookie からセッションを読む。SPA の画面の要求でも読む（ログインが要るかを決めるため）。
// 別の口（KOS）のセッションは、realm が違うので読まない（SPEC-21 21-FR-95）。
func posSession(ident *sessions.Service, c web.Cookies, log *slog.Logger) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tok := c.Session(r)
			if tok == "" {
				next.ServeHTTP(w, r)
				return
			}
			p, err := ident.ResolveIn(r.Context(), session.RealmPOS, tok)
			if err != nil {
				log.ErrorContext(r.Context(), "pos: resolve session", "err", err)
				http.Error(w, "service unavailable", http.StatusServiceUnavailable)
				return
			}
			if p == nil {
				c.ClearSession(w)
				next.ServeHTTP(w, r)
				return
			}
			ctx := principal.WithPrincipal(r.Context(), p)
			ctx = tx.WithActor(ctx, tx.Actor{PersonID: p.PersonID, IsAdmin: p.IsAdmin})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// posSiteHandler は POS の SPA を配る。画面（拡張子のないパス）は Kosensai ID のログインを要る。
// ログインなしの画面は店舗側のログインの画面（SPA の /login。FedCM を試し、別の入口を残す）へ送る。
// 来場者の画面（/m）と共用端末（/device）・ログインの画面（/login）と、ファイル（manifest・sw.js・assets）はログインなし（21-FR-94）。
type posSiteHandler struct{ site POSStaticSite }

func (h posSiteHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.site.Site == nil {
		httpx.WriteProblem(w, r, http.StatusNotFound, "not-found", "not found", "")
		return
	}
	p := r.URL.Path
	if isPOSFile(p) || isPOSPublicPage(p) || principal.PrincipalFrom(r.Context()) != nil {
		h.site.ServeHTTP(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, posLoginPage+"?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
}

// isPOSFile は拡張子のあるパス（ファイル）かどうか。
func isPOSFile(p string) bool { return strings.Contains(path.Base(p), ".") }

// isPOSPublicPage はログインなしで開く画面（来場者と共用端末、店舗側のログインの画面）かどうか。
func isPOSPublicPage(p string) bool {
	return p == "/m" || strings.HasPrefix(p, "/m/") || p == "/device" || strings.HasPrefix(p, "/device/") || p == posLoginPage
}

// posErrorHandler は、POS のログインが失敗したときの画面（HTML）。理由は ?error= のコードで決まる。
func posErrorHandler(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("error")
	msg := "ログインできませんでした。もう一度お試しください。"
	status := http.StatusUnauthorized
	switch code {
	case "not-invited":
		msg = "このアカウントは、高専祭の運営（KOS）に登録されていないため、POS を使えません。"
		status = http.StatusForbidden
	case "inactive":
		msg = "このアカウントは現在使えない状態のため、POS にログインできません。"
		status = http.StatusForbidden
	case "join-invalid":
		msg = "招待が無効なため、POS にログインできません。"
		status = http.StatusForbidden
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<!DOCTYPE html><html lang="ja"><meta charset="utf-8"><title>ログイン</title>
<body><main><h1>POS にログインできません</h1><p>%s</p>
<p><a href="%s?next=%%2F">もう一度ログインする</a></p>
<p class="code">コード: %s</p></main></body></html>`, html.EscapeString(msg), posLoginPath, html.EscapeString(code))
}
