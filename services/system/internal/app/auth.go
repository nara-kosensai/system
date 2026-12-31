package app

import (
	"fmt"
	"log/slog"

	"github.com/google/wire"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/tx"
	authhttp "github.com/fumikun/hr/libs/go/rp/auth/adapter/in/http"
	authapp "github.com/fumikun/hr/libs/go/rp/auth/app"
	"github.com/fumikun/hr/libs/go/rp/sessions"
	accountsclient "github.com/fumikun/hr/services/system/internal/accounts/client"
	idpg "github.com/fumikun/hr/services/system/internal/identity/adapter/out/pg"
	idapp "github.com/fumikun/hr/services/system/internal/identity/app"
	inviteapp "github.com/fumikun/hr/services/system/internal/invite/app"
)

// AuthSet は Kosensai ID（accounts）の RP（ログイン・再認証・ログアウト・イベント）の部品。
var AuthSet = wire.NewSet(ProvideAuthOP, ProvideAuthService, ProvideAuthHTTP, ProvideAccountsClient)

// ProvideAccountsClient は KOS から Kosensai ID の内部 API を呼ぶ口。ACCOUNTS_ISSUER がなければ nil（連携しない）。
// Microsoft Entra ID に直接つなぐとき（AUTH_PROVIDER=entra）は、ACCOUNTS_ISSUER が残っていても nil（停止・再開・退会は KOS の中だけ）。
func ProvideAccountsClient(cfg *config.Config) (*accountsclient.Client, error) {
	if cfg.EntraEnabled() {
		return nil, nil
	}
	// ACCOUNTS_ISSUER がなければ、Kosensai ID とは連携しない（開発・試験。KOS だけで動く）
	if cfg.AccountsIssuer == "" {
		return nil, nil
	}
	key, err := authapp.ParseES256PEM(cfg.SystemServiceKey)
	if err != nil {
		return nil, fmt.Errorf("SYSTEM_SERVICE_KEY: %w", err)
	}
	return accountsclient.New(accountsclient.Config{Issuer: cfg.AccountsIssuer, BaseURL: cfg.AccountsInternalURL,
		ClientID: cfg.SystemServiceClientID, Key: key, KeyID: authapp.KeyID(key)}), nil
}

// ProvideAuthOP は Kosensai ID（OpenID Provider）との通信。RP の鍵で PAR を署名し、登録チケットも同じ鍵で作る。
// SYSTEM_OIDC_KEY がなければ、鍵なし（RP は使えない。登録チケットも作れない）。
func ProvideAuthOP(cfg *config.Config) (*authapp.OP, error) {
	// Entra に直接つなぐときは、Kosensai ID の鍵（SYSTEM_OIDC_KEY）は要らない
	if cfg.EntraEnabled() {
		return nil, nil
	}
	key, err := authapp.ParseES256PEM(cfg.SystemOIDCKey)
	if err != nil {
		return nil, fmt.Errorf("SYSTEM_OIDC_KEY: %w", err)
	}
	return authapp.NewOP(authapp.OPConfig{Issuer: cfg.AccountsIssuer, ClientID: cfg.SystemOIDCClientID, Key: key, KeyID: authapp.KeyID(key)}), nil
}

// ProvideAuthService は KOS の RP の流れを組み立てる。SYSTEM_OIDC_KEY がなければ、ログインは 503 になる（起動は止めない）。
// Microsoft Entra ID に直接つなぐとき（AUTH_PROVIDER=entra）は、Entra の RP と、Entra のアカウントと人の対応を使う。
func ProvideAuthService(cfg *config.Config, log *slog.Logger, ident *idapp.Service, st *idpg.Store, r *tx.PgxRunner, c clock.Clock, inv *inviteapp.Service, op *authapp.OP, rec auditport.Recorder, ph *idapp.PhotoService) (*authapp.Service, error) {
	svc := &authapp.Service{
		OP:       op,
		Sessions: ident, Pre: st, Replay: st, Runner: r, Clock: c, Log: log,
		SiteURL: cfg.AuthURL, Issuer: cfg.AccountsIssuer, ClientID: cfg.SystemOIDCClientID,
		// 招待のリンクからの登録（登録チケットつきのログイン）
		Joiner: signupJoiner{S: inv},
	}
	if cfg.EntraEnabled() {
		ent, err := authapp.NewEntra(authapp.NewEntraConfig(cfg.Entra))
		if err != nil {
			return nil, fmt.Errorf("AUTH_MICROSOFT_ENTRA_ID: %w", err)
		}
		svc.OP, svc.Issuer, svc.ClientID = nil, "", ""
		svc.Entra = ent
		// 学校のアカウントがあれば、招待なしで登録できる（所属は、あとで招待コードで付ける）
		svc.Registrar = signupJoiner{S: inv}
		svc.Logins = &sessions.Logins{Store: st, Runner: r, Clock: c, Audit: rec}
		// Microsoft アカウントの写真を、人のアイコンとして保存する（同意つきの取り込みと、ふつうのログインの取り直し）
		svc.Photos = ph
	}
	return svc, nil
}

// ProvideAuthHTTP は RP の HTTP の入口。
func ProvideAuthHTTP(svc *authapp.Service, cfg *config.Config, log *slog.Logger, inv *inviteapp.Service) *authhttp.Handler {
	return &authhttp.Handler{Svc: svc, Cookies: authhttp.Cookies{Secure: cfg.SecureCookies()}, Log: log, Secure: cfg.SecureCookies(), TrustProxy: cfg.TrustProxy,
		Signup: signupStarter{S: inv}}
}

// errAccountsUnavailable は Kosensai ID の内部 API が使えないとき（KOS の操作は止める）。
var errAccountsUnavailable = accountsclient.ErrUnavailable
