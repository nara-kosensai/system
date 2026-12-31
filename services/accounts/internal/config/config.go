// Package config は Kosensai ID（services/accounts）の設定を環境変数から読む。
//
// KOS（libs/go/platform/config）の設定とは分ける。KOS の設定には KOS だけの値（旧 Hono・投票・ジオコーディング）があり、
// Kosensai ID はそれを持たないため。共通の部品（暗号・メール・パスキー）の入力の形だけを合わせる。
package config

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Config は Kosensai ID の設定。
type Config struct {
	SystemEventsURL string // SYSTEM_EVENTS_URL（空なら KOS へのイベントは送らない）
	SystemClientID  string // SYSTEM_OIDC_CLIENT_ID（イベントの aud）
	ReturnOrigins   []string
	Env             string // development | test | production（APP_ENV。既定 development）
	Addr            string // 待ち受けのアドレス（ADDR。既定 :3002）
	DatabaseURL     string // ACCOUNTS_DATABASE_URL（KOS の DATABASE_URL とは別の DB）

	// IDPublicOrigin は Kosensai ID の公開の origin（ID_PUBLIC_ORIGIN。例: https://accounts.nara-kosensai.com）。
	// IdP の識別子（発行者・SAML の entityID）と、パスキーの origin、招待のリンク、Cookie の Secure の元になる（計画 §2-2）
	IDPublicOrigin string
	// AuthSecret は OTP の HMAC などの鍵の元（AUTH_SECRET。本番では弱い値を拒む）
	AuthSecret string
	// DevLogin は開発用ログインを要求するか（ACCOUNTS_DEV_LOGIN=true）。development かつループバックのときだけ有効
	DevLogin bool

	EntraClientID  string // AUTH_MICROSOFT_ENTRA_ID_ID
	EntraSecret    string // AUTH_MICROSOFT_ENTRA_ID_SECRET
	EntraAuthority string // AUTH_MICROSOFT_ENTRA_ID_AUTHORITY
	AllowedTenants []string
	AllowedDomains []string

	// Google（OIDC）と GitHub（OAuth）の連携。ID と秘密の両方が揃ったときだけ有効（決定 2026-12-20）。
	// 有効でも、最初のログインは Microsoft（連携がない人は Google・GitHub では入れない）
	GoogleClientID     string // GOOGLE_CLIENT_ID
	GoogleClientSecret string // GOOGLE_CLIENT_SECRET
	GitHubClientID     string // GITHUB_CLIENT_ID
	GitHubClientSecret string // GITHUB_CLIENT_SECRET

	// EncKeys は用途ごとの暗号の鍵（ENC_KEYS_TOTP など）。crypto.ParseKeyring の入力
	EncKeys map[string]string

	SMTPURL  string // SMTP_URL（空ならメールは送らない）
	MailFrom string // MAIL_FROM（既定 no-reply@nara-kosensai.com）

	// WebAuthnRPID はパスキーの RP ID（WEBAUTHN_RP_ID。登録可能ドメイン nara-kosensai.com）。
	WebAuthnRPID    string
	WebAuthnOrigins []string // WEBAUTHN_ORIGINS（既定は IDPublicOrigin）

	ShutdownTimeout time.Duration
	BodyLimitBytes  int64
	TrustProxy      int  // TRUST_PROXY（前段のプロキシの数）
	Compress        bool // COMPRESS=off で止める
}

// Load は環境変数（getenv）から設定を作る。必須の値がなければ、本番でなくても起動を止める。
func Load(getenv func(string) string) (*Config, error) {
	c := &Config{
		Env:                def(getenv("APP_ENV"), def(getenv("NODE_ENV"), "development")),
		Addr:               def(getenv("ADDR"), ":"+def(getenv("PORT"), "3002")),
		DatabaseURL:        getenv("ACCOUNTS_DATABASE_URL"),
		IDPublicOrigin:     strings.TrimRight(getenv("ID_PUBLIC_ORIGIN"), "/"),
		AuthSecret:         getenv("AUTH_SECRET"),
		DevLogin:           getenv("ACCOUNTS_DEV_LOGIN") == "true",
		EntraClientID:      getenv("AUTH_MICROSOFT_ENTRA_ID_ID"),
		EntraSecret:        getenv("AUTH_MICROSOFT_ENTRA_ID_SECRET"),
		EntraAuthority:     getenv("AUTH_MICROSOFT_ENTRA_ID_AUTHORITY"),
		AllowedTenants:     list(getenv("ALLOWED_TENANT_IDS")),
		AllowedDomains:     list(getenv("ALLOWED_EMAIL_DOMAINS")),
		GoogleClientID:     getenv("GOOGLE_CLIENT_ID"),
		GoogleClientSecret: getenv("GOOGLE_CLIENT_SECRET"),
		GitHubClientID:     getenv("GITHUB_CLIENT_ID"),
		GitHubClientSecret: getenv("GITHUB_CLIENT_SECRET"),
		SMTPURL:            getenv("SMTP_URL"),
		MailFrom:           def(getenv("MAIL_FROM"), "no-reply@nara-kosensai.com"),
		WebAuthnRPID:       getenv("WEBAUTHN_RP_ID"),
		// KOS（system）へのアカウントのイベント（署名つきの JWT）の送り先と、その audience（KOS の OIDC クライアント ID）
		SystemEventsURL: getenv("SYSTEM_EVENTS_URL"),
		SystemClientID:  getenv("SYSTEM_OIDC_CLIENT_ID"),
		Compress:        getenv("COMPRESS") != "off",
		EncKeys:         map[string]string{},
	}
	c.WebAuthnOrigins = list(getenv("WEBAUTHN_ORIGINS"))
	// 登録の後に戻ってよい KOS の origin（ACCOUNTS_RETURN_ORIGINS。例: https://system.nara-kosensai.com）
	c.ReturnOrigins = list(getenv("ACCOUNTS_RETURN_ORIGINS"))
	if len(c.WebAuthnOrigins) == 0 && c.IDPublicOrigin != "" {
		c.WebAuthnOrigins = []string{c.IDPublicOrigin}
	}
	for _, p := range []string{"totp", "oidc", "saml"} {
		if v := getenv("ENC_KEYS_" + strings.ToUpper(p)); v != "" {
			c.EncKeys[p] = v
		}
	}
	var err error
	c.ShutdownTimeout, err = time.ParseDuration(def(getenv("SHUTDOWN_TIMEOUT"), "30s"))
	if err != nil {
		return nil, fmt.Errorf("SHUTDOWN_TIMEOUT: %w", err)
	}
	c.BodyLimitBytes, err = strconv.ParseInt(def(getenv("BODY_LIMIT_BYTES"), "1048576"), 10, 64)
	if err != nil {
		return nil, fmt.Errorf("BODY_LIMIT_BYTES: %w", err)
	}
	if v := getenv("TRUST_PROXY"); v != "" {
		c.TrustProxy, err = strconv.Atoi(v)
		if err != nil || c.TrustProxy < 0 {
			return nil, errors.New("TRUST_PROXY must be a non-negative integer")
		}
	}
	return c, nil
}

// IsProduction は本番か。
func (c *Config) IsProduction() bool { return c.Env == "production" }

// SecureCookies は Cookie に Secure を付けるか（origin が https のとき）。
func (c *Config) SecureCookies() bool { return strings.HasPrefix(c.IDPublicOrigin, "https://") }

// IDOrigin は Kosensai ID の公開の origin（発行者・entityID・エンドポイントの元）。
func (c *Config) IDOrigin() string { return c.IDPublicOrigin }

// GoogleEnabled は Google の連携を有効にするか（ID と秘密の両方がある）。
func (c *Config) GoogleEnabled() bool { return c.GoogleClientID != "" && c.GoogleClientSecret != "" }

// GitHubEnabled は GitHub の連携を有効にするか（ID と秘密の両方がある）。
func (c *Config) GitHubEnabled() bool { return c.GitHubClientID != "" && c.GitHubClientSecret != "" }

// DevLoginEnabled は開発用ログインを有効にするか。development・ACCOUNTS_DEV_LOGIN=true・ループバックの origin のすべてが要る。
func (c *Config) DevLoginEnabled() bool {
	if !c.DevLogin || c.Env != "development" {
		return false
	}
	u, err := url.Parse(c.IDPublicOrigin)
	if err != nil {
		return false
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// ProductionProblems は本番で起動を止める設定の問題を返す（空なら起動してよい）。
func (c *Config) ProductionProblems() []string {
	if !c.IsProduction() {
		return nil
	}
	var out []string
	if c.DatabaseURL == "" {
		out = append(out, "ACCOUNTS_DATABASE_URL is required")
	}
	if c.IDPublicOrigin == "" || !strings.HasPrefix(c.IDPublicOrigin, "https://") {
		out = append(out, "ID_PUBLIC_ORIGIN must be an https:// origin in production")
	}
	if c.WebAuthnRPID == "" {
		out = append(out, "WEBAUTHN_RP_ID is required in production (the registrable domain, e.g. nara-kosensai.com)")
	}
	if len(c.AuthSecret) < 32 || weakSecret[c.AuthSecret] {
		out = append(out, "AUTH_SECRET must be at least 32 characters and not a placeholder")
	}
	if c.DevLogin {
		out = append(out, "ACCOUNTS_DEV_LOGIN must not be set in production")
	}
	return out
}

// weakSecret は .env.example の値や、よくある仮の値（本番で拒む）
var weakSecret = map[string]bool{"change-me": true, "secret": true, "dev-secret": true}

// Warnings は起動を止めないが、あとで困る設定の注意を返す。
// パスキーの RP ID は、ID_PUBLIC_ORIGIN の host の接尾辞でなければ、その origin では使えない。
func (c *Config) Warnings() []string {
	var w []string
	if c.WebAuthnRPID == "" {
		return append(w, "WEBAUTHN_RP_ID is not set; passkeys are disabled")
	}
	host := hostOf(c.IDPublicOrigin)
	if host != "" && host != c.WebAuthnRPID && !strings.HasSuffix(host, "."+c.WebAuthnRPID) {
		w = append(w, fmt.Sprintf("WEBAUTHN_RP_ID=%q is not a domain suffix of the ID_PUBLIC_ORIGIN host (%s)", c.WebAuthnRPID, host))
	}
	return w
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// OriginOf は URL の scheme・host・port だけを返す（パスは捨てる）。URL でなければ空。
func OriginOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func def(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

func list(v string) []string {
	var out []string
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}
