// Package config は POS（services/pos）の設定を環境変数から読み、起動時に検証する（01-FR-12）。
// DB は services/system と共用なので、DATABASE_URL と DB_APP_ROLE は KOS と同じ値を入れる。
package config

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	platform "github.com/fumikun/hr/libs/go/platform/config"
)

// Config は POS の設定。
type Config struct {
	Env         string // development | test | staging | production
	Addr        string // POS_ADDR（待ち受けるアドレス。既定 :3003）
	DatabaseURL string // DATABASE_URL（services/system と同じ DB。表の移行は system が持つ）
	DBAppRole   string // DB_APP_ROLE（接続後に SET ROLE する役割。空なら切り替えない。SPEC-09 09-FR-20）

	PublicOrigin   string // POS_PUBLIC_ORIGIN（https://pos.nara-kosensai.com。KOS の origin と違うこと）
	StaticDir      string // POS_STATIC_DIR（ビルド済みの POS の SPA。空なら SPA は配らず API と認証だけ）
	OIDCClientID   string // POS_OIDC_CLIENT_ID（Kosensai ID に登録する POS の client。既定 pos）
	OIDCKey        string // POS_OIDC_KEY（POS の RP の秘密鍵の PEM。ES256。本番で必須）
	AccountsIssuer string // ACCOUNTS_ISSUER（Kosensai ID の公開の origin。iss の値）

	// AuthProvider は認証の提供元（AUTH_PROVIDER。accounts が既定、entra は Microsoft Entra ID に直接つなぐ）
	AuthProvider string
	// Entra は AUTH_PROVIDER=entra のときの設定（KOS と同じ検査）
	Entra platform.EntraSettings

	// WebPushKey は Web Push の VAPID の秘密鍵（base64url の32バイト）。未設定なら Push は使えない（21-FR-53）
	WebPushKey     string
	WebPushSubject string

	// devLogin は AUTH_DEV_LOGIN=true。ステージングだけで働く（DevLoginEnabled）
	devLogin bool

	TrustProxy      int  // TRUST_PROXY（X-Forwarded-For を信用する、前段のプロキシの段数）
	Compress        bool // COMPRESS=off で応答の圧縮を止める
	BodyLimitBytes  int64
	ShutdownTimeout time.Duration
}

// SecureCookies は Cookie に Secure と __Host- を付けるかを返す（origin が https のとき）。
func (c *Config) SecureCookies() bool { return strings.HasPrefix(c.PublicOrigin, "https://") }

// IsProduction は本番かを返す。
func (c *Config) IsProduction() bool { return c.Env == "production" }

// IsStaging はステージングかを返す。
func (c *Config) IsStaging() bool { return c.Env == "staging" }

// DevLoginEnabled は、テストアカウントを選ぶだけのログインを使うかを返す。APP_ENV=staging・AUTH_DEV_LOGIN=true で、
// POS_PUBLIC_ORIGIN がステージングの origin のときだけ（手元の開発は Kosensai ID を使うので、働かない）。
func (c *Config) DevLoginEnabled() bool {
	return c.IsStaging() && c.devLogin && platform.IsStagingOrigin(c.PublicOrigin)
}

// Load は環境変数（getenv）から設定を読み、検証する。誤りがあればすべてまとめて返す。
func Load(getenv func(string) string) (*Config, error) {
	c := &Config{
		Env:            def(getenv("APP_ENV"), def(getenv("NODE_ENV"), "development")),
		Addr:           def(getenv("POS_ADDR"), ":3003"),
		DatabaseURL:    getenv("DATABASE_URL"),
		DBAppRole:      getenv("DB_APP_ROLE"),
		PublicOrigin:   strings.TrimRight(getenv("POS_PUBLIC_ORIGIN"), "/"),
		StaticDir:      getenv("POS_STATIC_DIR"),
		OIDCClientID:   def(getenv("POS_OIDC_CLIENT_ID"), "pos"),
		OIDCKey:        getenv("POS_OIDC_KEY"),
		AccountsIssuer: strings.TrimRight(getenv("ACCOUNTS_ISSUER"), "/"),
		WebPushKey:     getenv("WEBPUSH_VAPID_PRIVATE_KEY"),
		WebPushSubject: def(getenv("WEBPUSH_SUBJECT"), "mailto:no-reply@nara-kosensai.com"),
		Compress:       getenv("COMPRESS") != "off",
		devLogin:       getenv("AUTH_DEV_LOGIN") == "true",
	}
	var errs []error
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is not set"))
	}
	if u, err := url.Parse(c.PublicOrigin); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != "" {
		errs = append(errs, errors.New("POS_PUBLIC_ORIGIN must be an origin such as https://pos.example.com (no path)"))
	}
	// KOS の origin（AUTH_URL）は、同じでないことを確かめるためだけに読む
	if hr := getenv("AUTH_URL"); hr != "" && platform.OriginOf(c.PublicOrigin) == platform.OriginOf(hr) {
		errs = append(errs, errors.New("POS_PUBLIC_ORIGIN must be a different origin from AUTH_URL (the cookies of the two hosts must not mix)"))
	}
	provider, err := platform.ParseAuthProvider(getenv("AUTH_PROVIDER"))
	if err != nil {
		errs = append(errs, err)
	}
	c.AuthProvider = provider
	c.Entra = platform.ReadEntra(getenv)
	errs = append(errs, platform.CheckAuthProvider(c.AuthProvider, c.Entra, c.IsProduction())...)
	// 本番の origin のまま APP_ENV=staging にすると、誰でも管理者になれるログインが本番で開くので、起動させない（KOS と同じ）
	if c.IsStaging() && !platform.IsStagingOrigin(c.PublicOrigin) {
		errs = append(errs, errors.New("APP_ENV=staging requires POS_PUBLIC_ORIGIN to be https:// with a host whose first label ends with -staging (e.g. https://pos-staging.nara-kosensai.com)"))
	}
	if c.IsProduction() && getenv("AUTH_DEV_LOGIN") != "" {
		errs = append(errs, errors.New("AUTH_DEV_LOGIN must not be set in production"))
	}
	// Kosensai ID（accounts）でつなぐときだけ、その設定が要る（entra のときは ACCOUNTS_ISSUER を使わない）
	if c.AuthProvider == platform.AuthProviderAccounts && c.AccountsIssuer == "" && !c.DevLoginEnabled() {
		errs = append(errs, errors.New("ACCOUNTS_ISSUER is not set (the POS signs in with Kosensai ID)"))
	}
	if c.ShutdownTimeout, err = time.ParseDuration(def(getenv("SHUTDOWN_TIMEOUT"), "30s")); err != nil {
		errs = append(errs, errors.New("SHUTDOWN_TIMEOUT is not a duration (e.g. 30s)"))
	}
	if c.BodyLimitBytes, err = strconv.ParseInt(def(getenv("BODY_LIMIT_BYTES"), "1048576"), 10, 64); err != nil || c.BodyLimitBytes <= 0 {
		errs = append(errs, errors.New("BODY_LIMIT_BYTES is not a positive integer"))
	}
	if v := getenv("TRUST_PROXY"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			errs = append(errs, errors.New("TRUST_PROXY must be an integer of 0 or more"))
		}
		c.TrustProxy = n
	}
	if c.IsProduction() {
		if !c.SecureCookies() {
			errs = append(errs, errors.New("POS_PUBLIC_ORIGIN は https:// で始まる必要があります"))
		}
		if c.AuthProvider == platform.AuthProviderAccounts && c.OIDCKey == "" {
			errs = append(errs, errors.New("POS_OIDC_KEY is required in production (the POS's RP key, ES256 PEM)"))
		}
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("not starting because the configuration is invalid: %w", errors.Join(errs...))
	}
	return c, nil
}

func def(v, d string) string {
	if v == "" {
		return d
	}
	return v
}
