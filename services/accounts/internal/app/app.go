// Package app は Kosensai ID の組み立て（配線）と HTTP の入口。
//
// 組み立ては手で書く（Wire は使わない）。KOS の internal/app のような生成物はなく、どこで何を作るかを1か所で読める。
package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	auditpg "github.com/fumikun/hr/libs/go/audit/adapter/out/pg"
	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/libs/go/platform/db"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/lifecycle"
	"github.com/fumikun/hr/libs/go/platform/mail"
	"github.com/fumikun/hr/libs/go/platform/outbox"
	"github.com/fumikun/hr/libs/go/platform/tx"
	bcpg "github.com/fumikun/hr/services/accounts/internal/buddycom/adapter/out/pg"
	bcapp "github.com/fumikun/hr/services/accounts/internal/buddycom/app"
	"github.com/fumikun/hr/services/accounts/internal/config"
	"github.com/fumikun/hr/services/accounts/internal/identity/adapter/in/web"
	idpg "github.com/fumikun/hr/services/accounts/internal/identity/adapter/out/pg"
	idapp "github.com/fumikun/hr/services/accounts/internal/identity/app"
	"github.com/fumikun/hr/services/accounts/internal/webui"
)

// Build は設定から Kosensai ID の全体を組み立てる。返す cleanup は DB のプールを閉じる。
func Build(ctx context.Context, cfg *config.Config, log *slog.Logger, version string) (*Server, func(), error) {
	if problems := cfg.ProductionProblems(); len(problems) > 0 {
		return nil, nil, fmt.Errorf("設定の問題（本番）: %v", problems)
	}
	for _, w := range cfg.Warnings() {
		log.Warn("config", "warning", w)
	}
	if cfg.DatabaseURL == "" {
		return nil, nil, fmt.Errorf("ACCOUNTS_DATABASE_URL is required")
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { pool.Close() }
	fail := func(err error) (*Server, func(), error) { cleanup(); return nil, nil, err }

	clk := clock.System{}
	ids := idgen.V7{}
	r := tx.NewRunner(pool)
	ring, err := crypto.ParseKeyring(cfg.EncKeys)
	if err != nil {
		return fail(err)
	}
	rec := auditpg.NewRecorder(r, clk, ids)
	var recorder auditport.Recorder = rec

	tf := ProvideTOTP(r, pool, clk, ring, recorder, log)
	ob := outbox.NewStore(ids, clk)
	store := idpg.NewStore(r)
	svc := &idapp.Service{
		ReturnOrigins: cfg.ReturnOrigins,
		Store:         store, Runner: r, Clock: clk, IDs: ids, Audit: recorder, Log: log,
		DevLogin: cfg.DevLoginEnabled(), SiteURL: cfg.IDOrigin(),
		SecondFactor: totpSecondFactor{svc: tf},
		Events:       ob,
		TOTP:         totpAdmin{svc: tf},
	}
	if cfg.WebAuthnRPID != "" {
		wa, err := webauthn.New(&webauthn.Config{
			RPID: cfg.WebAuthnRPID, RPDisplayName: "Kosensai ID", RPOrigins: cfg.WebAuthnOrigins,
		})
		if err != nil {
			return fail(fmt.Errorf("webauthn: %w", err))
		}
		svc.WebAuthn = wa
	}
	if cfg.EntraClientID != "" && cfg.EntraSecret != "" {
		e, err := idapp.NewEntra(ctx, idapp.Entra{
			Authority: cfg.EntraAuthority, ClientID: cfg.EntraClientID, ClientSecret: cfg.EntraSecret,
			RedirectURL:    cfg.IDOrigin() + "/api/v1/auth/microsoft/callback",
			AllowedTenants: cfg.AllowedTenants, AllowedDomains: cfg.AllowedDomains,
		})
		if err != nil {
			return fail(err)
		}
		svc.Entra = e
	}
	if cfg.GoogleEnabled() {
		g, err := idapp.NewGoogle(ctx, idapp.Google{ClientID: cfg.GoogleClientID, ClientSecret: cfg.GoogleClientSecret,
			RedirectURL: cfg.IDOrigin() + "/api/v1/auth/google/callback"})
		if err != nil {
			return fail(err)
		}
		svc.Google = g
	}
	if cfg.GitHubEnabled() {
		svc.GitHub = idapp.NewGitHub(idapp.GitHub{ClientID: cfg.GitHubClientID, ClientSecret: cfg.GitHubClientSecret,
			RedirectURL: cfg.IDOrigin() + "/api/v1/auth/github/callback"})
	}
	if cfg.SMTPURL != "" && cfg.AuthSecret != "" {
		m, err := mail.NewSMTP(cfg.SMTPURL, cfg.MailFrom)
		if err != nil {
			return fail(err)
		}
		svc.Mailer = m
	}
	svc.Notifier = personMailer{people: svc.Store, mail: svc.Mailer, log: log}

	// Buddycom の利用の許可の写し（KOS から同期する。SAML の判定はここだけを読む）
	bcSvc := &bcapp.Service{Store: bcpg.NewStore(r), Clock: clk}
	// OpenID Connect の Provider（SPEC-06）と SAML の IdP（SPEC-08）。封じ鍵（ENC_KEYS_OIDC・ENC_KEYS_SAML）がなければ入口は 503
	oidcSvc := ProvideOIDC(r, recorder, ring, cfg, clk, svc, log)
	oidcHTTP, err := ProvideOIDCHTTP(oidcSvc, cfg, log)
	if err != nil {
		return fail(err)
	}
	// Microsoft の認可の開始で、認可の続きに付いた登録チケットの招待を渡す（決定 6）
	svc.SignupOf = oidcSvc.SignupInviteOf
	samlSvc := ProvideSAML(r, recorder, ring, cfg, clk, bcSvc, svc, svc.Mailer)
	samlHTTP := ProvideSAMLHTTP(samlSvc, cfg, log)
	// FedCM（SPEC-07）: IdP の設定・accounts・id_assertion・disconnect。ログインは OIDC と同じ口を読む
	fedSvc := ProvideFedCM(oidcSvc, oidcSessions{Ident: svc}, recorder, oidcDirectory{R: r}, cfg)
	fedHTTP := ProvideFedCMHTTP(fedSvc, cfg, log)

	limiter := ProvideRateLimiter(r, clk)
	rules, err := ProvideOpRules()
	if err != nil {
		return fail(err)
	}
	ident := &IdentityHandler{Svc: svc, Cookies: web.Cookies{Secure: cfg.SecureCookies()}, Cfg: cfg}
	apiS := &APIServer{
		IdentityHandler:  ident,
		TOTPHandler:      &TOTPHandler{Svc: tf, Ident: svc, Cookies: web.Cookies{Secure: cfg.SecureCookies()}, Cfg: cfg, Log: log},
		MetaHandler:      &MetaHandler{Version: version, Features: features(cfg, svc)},
		OIDCHandler:      &OIDCHandler{Svc: oidcSvc},
		SAMLHandler:      &SAMLHandler{Svc: samlSvc},
		BuddycomHandler:  &BuddycomHandler{Svc: bcSvc},
		ProvisionHandler: &ProvisionHandler{Svc: svc},
	}
	apiH, internalH := newAPIHandler(cfg, log, apiS, rules, svc, oidcSvc)
	drain := &lifecycle.Drain{}
	sessions := ProvideSessionMiddleware(cfg, svc, ident.Cookies, log)
	h := buildHandler(cfg, log, pool, drain, apiH, internalH, sessions, RateLimit(limiter, log, rateTrust(cfg)),
		func(mux *http.ServeMux) {
			oidcHTTP.Register(mux)
			fedHTTP.Register(mux)
			mux.HandleFunc("GET /saml/metadata", samlHTTP.Metadata)
			mux.HandleFunc("GET /saml/sso", samlHTTP.SSO)
			mux.HandleFunc("POST /saml/sso", samlHTTP.SSO)
			// 人の画面（ログイン・同意・登録・設定）。API と同じ origin で配る
			webui.Register(mux)
		})

	// 購読: 人のセッションが終わったら、OIDC のトークンを失効させ、Back-Channel Logout を送る（06-FR-15・41）
	dispatcher := outbox.NewDispatcher(r, clk, log, OIDCSessionsSubscriber{Svc: oidcSvc},
		// KOS（system）へ人の状態・写しの変化を送る（署名つき JWT。KOSENSAI_ID_PLAN.md §4）
		&SystemEventsSubscriber{URL: cfg.SystemEventsURL, Audience: cfg.SystemClientID, Issuer: cfg.IDOrigin(), Signer: oidcSvc, People: store, Log: log})
	srv := &Server{
		Cfg: cfg, Log: log, Pool: pool, Drain: drain, Dispatcher: dispatcher, Handler: h,
		Workers: []func(context.Context){oidcKeyWorker(oidcSvc, log, clk), samlExpiryWorker(samlSvc, log, clk)},
		Cleanup: func(ctx context.Context) {
			for {
				if err := store.Cleanup(ctx, clk.Now()); err != nil && ctx.Err() == nil {
					log.WarnContext(ctx, "identity: cleanup", "err", err)
				}
				if err := oidcSvc.Cleanup(ctx); err != nil && ctx.Err() == nil {
					log.WarnContext(ctx, "oidc: cleanup", "err", err)
				}
				if err := samlSvc.Cleanup(ctx); err != nil && ctx.Err() == nil {
					log.WarnContext(ctx, "saml: cleanup", "err", err)
				}
				rateCleanup(ctx, limiter, log)
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Hour):
				}
			}
		},
	}
	return srv, cleanup, nil
}

// features は設定が揃っていて使える機能（01-FR-04）
func features(cfg *config.Config, svc *idapp.Service) []string {
	var f []string
	if svc.WebAuthn != nil {
		f = append(f, "passkey")
	}
	if svc.ProviderEnabled("microsoft") {
		f = append(f, "microsoft")
	}
	if svc.ProviderEnabled("google") {
		f = append(f, "google")
	}
	if svc.ProviderEnabled("github") {
		f = append(f, "github")
	}
	if cfg.DevLoginEnabled() {
		f = append(f, "dev_login")
	}
	return f
}
