// Package config は環境変数から設定を読み、起動時に検証する（01-FR-12）。
// KOS（services/system）が使う設定だけを持つ。ID（ログイン・パスキー・SAML・OIDC の Provider）は
// Kosensai ID（services/accounts）の設定であり、ここにはない（KOSENSAI_ID_PLAN.md §5）。
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Config は KOS の設定。
type Config struct {
	Env         string // development | test | production
	Addr        string // Go が外向きに待ち受けるアドレス（既定 :3001）
	DatabaseURL string
	// DBAppRole は接続後に SET ROLE する役割（既定は空。hr_app にすると RLS が効く。SPEC-09 09-FR-20）
	DBAppRole string
	// AuthURL は KOS の公開の URL（AUTH_URL）。RP の戻り先・Cookie の Secure・招待のリンクの元になる
	AuthURL      string
	AuthDevLogin bool // 何か設定されている（本番では拒否する）
	devLoginTrue bool
	// EncKeys は用途ごとのエンベロープ暗号化の主鍵（"kid:base64,kid:base64"）。先頭が現役の鍵
	EncKeys map[string]string
	// BuddycomLegacyKey は移行前の暗号化の鍵（BUDDYCOM_ENC_KEY、base64 の32バイト）。旧い形の暗号文を読むときだけ使う（nil は未設定）
	BuddycomLegacyKey []byte
	ShutdownTimeout   time.Duration
	BodyLimitBytes    int64

	// SMTPURL はメールの送信先（smtp://user:pass@host:587）。空なら KOS からメールを送らない
	SMTPURL  string
	MailFrom string
	// WebPushKey は Web Push の VAPID の秘密鍵（base64url の32バイト）。未設定なら Push は使えない（SPEC-21 21-FR-53）
	WebPushKey     string
	WebPushSubject string // VAPID の連絡先（mailto: か https:）
	// 来場者アプリの取り込み（得票数・カタログ。SPEC-02 段6の一部）。未設定ならその機能は無効
	VotesAPIURL        string
	VotesAPIToken      string
	VotesCandidatesURL string
	VotesCatalogURL    string
	// RetentionEnabled は個人情報の自動消去（SPEC-19 19-FR-61・62）を動かすか。既定は止めておく（RETENTION_ENABLED=true で動く）
	RetentionEnabled bool
	// RetentionDryRun は自動消去を、消さずに件数だけ数えるか。既定は真（RETENTION_DRY_RUN=false で本当に消す）
	RetentionDryRun bool
	// TrustProxy は X-Forwarded-For を信用する、前段のプロキシの段数（0 なら接続元の IP を使う）
	TrustProxy int
	// Compress は応答を圧縮するか（既定 true。COMPRESS=off で止める）
	Compress bool
	// GotenbergURL は PDF の変換サービス（SPEC-13 13-FR-25）の宛先。空なら PDF は作らない（JSON のまま）
	GotenbergURL string
	// Kosensai ID（services/accounts）を OIDC の Provider とする KOS の RP の設定（KOSENSAI_ID_PLAN.md §5 の 3）。
	// AccountsIssuer は accounts の公開の origin（ACCOUNTS_ISSUER。iss の値）
	AccountsIssuer string
	// AccountsInternalURL は accounts の内部 API の base（…/api/v1。空なら AccountsIssuer を使う）
	AccountsInternalURL string
	// SystemOIDCClientID は KOS の login の client（private_key_jwt。aud にもなる）。SystemOIDCKey は PEM の秘密鍵（ES256）
	SystemOIDCClientID string
	SystemOIDCKey      string
	// SystemServiceClientID は KOS から accounts の内部 API を呼ぶ service クライアント（client_credentials + private_key_jwt）
	SystemServiceClientID string
	SystemServiceKey      string
	// StaticDir はビルド済みの SPA（web/dist）。空なら SPA は配らず API だけ（開発では Vite が配る）
	StaticDir string
	// HighsPath は割り当てのソルバー（HiGHS）の実行ファイルの場所（HIGHS_PATH。/tmp に書けることが要る）。空なら割り当ては「solver is not configured」で失敗する
	HighsPath string
	// POSPublicOrigin は POS（模擬店のレジ。services/pos。別のプロセス）の公開の origin（POS_PUBLIC_ORIGIN）。
	// KOS の画面の「レジを開く」のリンクにだけ使う。空ならリンクを出さない
	POSPublicOrigin string
	// 添付ファイルの保存先（SPEC-11 11-FR-50・54、SPEC-19 19-NFR-21）。R2_* は四つ揃うか、四つとも空（まとめて検査する）。
	// 空なら添付は DB に置く（開発・テスト、と R2 を設定するまでの仮置き）。
	R2Endpoint        string // R2_ENDPOINT（https://<account>.r2.cloudflarestorage.com）
	R2Bucket          string // R2_BUCKET（非公開のバケット）
	R2AccessKeyID     string // R2_ACCESS_KEY_ID（そのバケットだけの Object Read & Write の API トークン）
	R2SecretAccessKey string // R2_SECRET_ACCESS_KEY
	// FilesAddr は配信の口の待ち受け先（FILES_ADDR。既定 :3004）。FilesPublicOrigin が空なら配信の口は開かない
	FilesAddr         string
	FilesPublicOrigin string // FILES_PUBLIC_ORIGIN（https://files.nara-kosensai.com。開発は http://localhost:3004）
	// MCPRedirectURIs は AI アプリ（MCP）の認可の戻り先のうち、完全に一致で許す URL（MCP_REDIRECT_URIS。SPEC-24 24-FR-12）。
	// http://localhost と http://127.0.0.1 のループバックは、別に許す
	MCPRedirectURIs []string
	// MCPFileHosts は、AI アプリ（ChatGPT など）が渡す PDF の取得先（download_url）のホストのうち、許すもの（MCP_FILE_HOSTS。カンマ区切り）。
	// 空なら、ChatGPT からの PDF の受け取りは止まる（公式の資料で取得先を確かめたホストだけを入れる）
	MCPFileHosts []string
	// ステージング環境に入れる人を写す Cloudflare Access（SPEC-26）。三つ揃えるか、すべて空（空なら画面は「未設定」と出す）
	StagingAccessGroups   []StagingAccessGroup // STAGING_ACCESS_GROUPS（名前=Rule group の id。カンマ区切り）
	CloudflareAccountID   string               // CLOUDFLARE_ACCOUNT_ID
	CloudflareAccessToken string               // CLOUDFLARE_ACCESS_TOKEN（Rule group の読み書きだけの API トークン）
	CloudflareAPIURL      string               // CLOUDFLARE_API_URL（試験用。既定は https://api.cloudflare.com/client/v4）
	FilesURLKey           []byte               // FILES_URL_KEY（配信の URL に署名する HMAC 鍵。base64 の32バイト。FilesPublicOrigin があるときは必須）
	// AuthProvider は認証の提供元（AUTH_PROVIDER。accounts が既定、entra は Microsoft Entra ID に直接つなぐ）
	AuthProvider string
	// Entra は AUTH_PROVIDER=entra のときの設定（それ以外では読んでも使わない）
	Entra EntraSettings
	// Warnings は起動時に警告として出すこと（本番で未設定のものなど。起動は止めない）
	Warnings []string
}

// R2Enabled は R2 を保存先にするかを返す（R2_ENDPOINT など四つが揃っているとき）。
func (c *Config) R2Enabled() bool { return c.R2Endpoint != "" }

// FilesEnabled は配信の口（別オリジンの files）を開くかを返す（FILES_PUBLIC_ORIGIN があるとき）。
func (c *Config) FilesEnabled() bool { return c.FilesPublicOrigin != "" }

// POSEnabled は POS へのリンクを出すかを返す（POS_PUBLIC_ORIGIN があるとき）。
func (c *Config) POSEnabled() bool { return c.POSPublicOrigin != "" }

// DevLoginEnabled は開発用ログインを有効にするかを返す。AUTH_DEV_LOGIN=true のうえで、次のどちらか。
//   - 手元の開発: APP_ENV=development で、AUTH_URL が localhost
//   - ステージング: APP_ENV=staging（AUTH_URL は StagingProblems が起動時に確かめる）
func (c *Config) DevLoginEnabled() bool {
	if !c.devLoginTrue {
		return false
	}
	u, err := url.Parse(c.AuthURL)
	if err != nil {
		return false
	}
	switch c.Env {
	case "development":
		return isLoopbackHost(u.Hostname())
	case "staging":
		return isStagingURL(u)
	}
	return false
}

// OriginOf は URL の scheme・host・port だけを返す（パスは捨てる）。URL でなければ空。
func OriginOf(raw string) string {
	u := strings.TrimRight(raw, "/")
	if i := strings.Index(u, "://"); i >= 0 {
		if j := strings.Index(u[i+3:], "/"); j >= 0 {
			u = u[:i+3+j]
		}
	}
	return u
}

// SecureCookies は Cookie に Secure と __Host- を付けるかを返す（https のとき）。
func (c *Config) SecureCookies() bool { return strings.HasPrefix(c.AuthURL, "https://") }

// IsProduction は本番かを返す。
func (c *Config) IsProduction() bool { return c.Env == "production" }

// IsStaging はステージングかを返す。
func (c *Config) IsStaging() bool { return c.Env == "staging" }

// Load は環境変数（getenv）から設定を読み、検証する。誤りがあればすべてまとめて返す。
func Load(getenv func(string) string) (*Config, error) {
	c := &Config{
		Env:            def(getenv("APP_ENV"), def(getenv("NODE_ENV"), "development")),
		Addr:           def(getenv("ADDR"), ":"+def(getenv("PORT"), "3001")),
		DatabaseURL:    getenv("DATABASE_URL"),
		DBAppRole:      getenv("DB_APP_ROLE"),
		AuthURL:        getenv("AUTH_URL"),
		AuthDevLogin:   getenv("AUTH_DEV_LOGIN") != "",
		devLoginTrue:   getenv("AUTH_DEV_LOGIN") == "true",
		EncKeys:        map[string]string{},
		Compress:       getenv("COMPRESS") != "off",
		StaticDir:      getenv("STATIC_DIR"),
		HighsPath:      getenv("HIGHS_PATH"),
		GotenbergURL:   getenv("GOTENBERG_URL"),
		SMTPURL:        getenv("SMTP_URL"),
		MailFrom:       def(getenv("MAIL_FROM"), "no-reply@nara-kosensai.com"),
		WebPushKey:     getenv("WEBPUSH_VAPID_PRIVATE_KEY"),
		WebPushSubject: def(getenv("WEBPUSH_SUBJECT"), "mailto:no-reply@nara-kosensai.com"),

		VotesAPIURL:           getenv("VOTES_API_URL"),
		VotesAPIToken:         getenv("VOTES_API_TOKEN"),
		VotesCandidatesURL:    getenv("VOTES_CANDIDATES_URL"),
		VotesCatalogURL:       getenv("VOTES_CATALOG_URL"),
		AccountsIssuer:        strings.TrimRight(getenv("ACCOUNTS_ISSUER"), "/"),
		AccountsInternalURL:   strings.TrimRight(getenv("ACCOUNTS_INTERNAL_URL"), "/"),
		SystemOIDCClientID:    getenv("SYSTEM_OIDC_CLIENT_ID"),
		SystemOIDCKey:         getenv("SYSTEM_OIDC_KEY"),
		SystemServiceClientID: getenv("SYSTEM_SERVICE_CLIENT_ID"),
		SystemServiceKey:      getenv("SYSTEM_SERVICE_KEY"),
		POSPublicOrigin:       strings.TrimRight(getenv("POS_PUBLIC_ORIGIN"), "/"),
		R2Endpoint:            strings.TrimRight(getenv("R2_ENDPOINT"), "/"),
		R2Bucket:              getenv("R2_BUCKET"),
		R2AccessKeyID:         getenv("R2_ACCESS_KEY_ID"),
		R2SecretAccessKey:     getenv("R2_SECRET_ACCESS_KEY"),
		FilesAddr:             def(getenv("FILES_ADDR"), ":3004"),
		FilesPublicOrigin:     strings.TrimRight(getenv("FILES_PUBLIC_ORIGIN"), "/"),
	}
	var errs []error
	if v := getenv("BUDDYCOM_ENC_KEY"); v != "" {
		k, err := base64.StdEncoding.DecodeString(v)
		if err != nil || len(k) != 32 {
			errs = append(errs, errors.New("BUDDYCOM_ENC_KEY must be 32 bytes encoded in base64"))
		}
		c.BuddycomLegacyKey = k
	}
	// KOS が使う用途の鍵だけを読む（TOTP・SAML・OIDC の鍵は Kosensai ID だけが持つ）
	for _, p := range []string{"buddycom", "sensitive", "files"} {
		if v := getenv("ENC_KEYS_" + strings.ToUpper(p)); v != "" {
			c.EncKeys[p] = v
		}
	}
	var err error
	c.ShutdownTimeout, err = time.ParseDuration(def(getenv("SHUTDOWN_TIMEOUT"), "30s"))
	if err != nil {
		errs = append(errs, errors.New("SHUTDOWN_TIMEOUT is not a duration (e.g. 30s)"))
	}
	c.RetentionEnabled = getenv("RETENTION_ENABLED") == "true"
	c.RetentionDryRun = getenv("RETENTION_DRY_RUN") != "false"
	c.BodyLimitBytes, err = strconv.ParseInt(def(getenv("BODY_LIMIT_BYTES"), "1048576"), 10, 64)
	if err != nil || c.BodyLimitBytes <= 0 {
		errs = append(errs, errors.New("BODY_LIMIT_BYTES is not a positive integer"))
	}
	if c.AuthURL != "" {
		if u, err := url.Parse(c.AuthURL); err != nil || u.Host == "" {
			errs = append(errs, errors.New("AUTH_URL is not a URL"))
		}
	}
	if c.POSEnabled() {
		if u, err := url.Parse(c.POSPublicOrigin); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != "" {
			errs = append(errs, errors.New("POS_PUBLIC_ORIGIN must be an origin such as https://pos.example.com (no path)"))
		}
		if OriginOf(c.POSPublicOrigin) == OriginOf(c.AuthURL) {
			errs = append(errs, errors.New("POS_PUBLIC_ORIGIN must be a different origin from AUTH_URL (the cookies of the two hosts must not mix)"))
		}
	}
	// R2 は四つ揃うか、四つとも空（11-FR-50）。一部だけの設定は取り違えの元なので、起動で止める
	r2Set := 0
	for _, v := range []string{c.R2Endpoint, c.R2Bucket, c.R2AccessKeyID, c.R2SecretAccessKey} {
		if v != "" {
			r2Set++
		}
	}
	if r2Set != 0 && r2Set != 4 {
		errs = append(errs, errors.New("R2_ENDPOINT, R2_BUCKET, R2_ACCESS_KEY_ID and R2_SECRET_ACCESS_KEY must be set together (all four, or none)"))
	}
	if c.R2Enabled() {
		if u, err := url.Parse(c.R2Endpoint); err != nil || u.Scheme != "https" || u.Host == "" || (u.Path != "" && u.Path != "/") {
			errs = append(errs, errors.New("R2_ENDPOINT must be an https:// origin such as https://<account>.r2.cloudflarestorage.com (no path)"))
		}
	}
	if c.GotenbergURL != "" {
		if u, err := url.Parse(c.GotenbergURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, errors.New("GOTENBERG_URL must be an http:// or https:// URL"))
		}
	}
	// 配信の口（SPEC-11 11-FR-54）。FILES_PUBLIC_ORIGIN があるときだけ開く。署名の鍵は必須
	if v := getenv("FILES_URL_KEY"); v != "" {
		k, err := base64.StdEncoding.DecodeString(v)
		if err != nil || len(k) != 32 {
			errs = append(errs, errors.New("FILES_URL_KEY must be 32 bytes encoded in base64"))
		}
		c.FilesURLKey = k
	}
	if c.FilesEnabled() {
		u, err := url.Parse(c.FilesPublicOrigin)
		switch {
		case err != nil || u.Host == "" || u.Path != "":
			errs = append(errs, errors.New("FILES_PUBLIC_ORIGIN must be an origin such as https://files.example.com (no path)"))
		case u.Scheme == "https":
		case u.Scheme == "http" && !c.IsProduction() && isLoopbackHost(u.Hostname()):
			// 開発の http://localhost:3004 だけ許す
		default:
			errs = append(errs, errors.New("FILES_PUBLIC_ORIGIN must be https:// (http:// is allowed only for localhost in development)"))
		}
		if len(c.FilesURLKey) == 0 {
			errs = append(errs, errors.New("FILES_PUBLIC_ORIGIN requires FILES_URL_KEY (32 bytes, base64; signs the short-lived download URLs)"))
		}
		if OriginOf(c.FilesPublicOrigin) == OriginOf(c.AuthURL) {
			errs = append(errs, errors.New("FILES_PUBLIC_ORIGIN must be a different origin from AUTH_URL (the files are served from their own host)"))
		}
		if c.FilesAddr == c.Addr {
			errs = append(errs, errors.New("FILES_ADDR must differ from ADDR"))
		}
	}
	c.MCPRedirectURIs = splitList(def(getenv("MCP_REDIRECT_URIS"), "https://claude.ai/api/mcp/auth_callback,https://claude.com/api/mcp/auth_callback"))
	for _, u := range c.MCPRedirectURIs {
		if pu, err := url.Parse(u); err != nil || pu.Scheme != "https" || pu.Host == "" {
			errs = append(errs, errors.New("MCP_REDIRECT_URIS must be a list of https:// absolute URLs"))
			break
		}
	}
	c.MCPFileHosts = splitList(getenv("MCP_FILE_HOSTS"))
	for _, h := range c.MCPFileHosts {
		if h == "" || strings.Contains(h, "/") || strings.Contains(h, ":") || strings.Contains(h, "@") {
			errs = append(errs, errors.New("MCP_FILE_HOSTS must be a list of host names (no scheme, port or path)"))
			break
		}
	}
	errs = append(errs, loadStagingAccess(c, getenv)...)
	if v := getenv("TRUST_PROXY"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			errs = append(errs, errors.New("TRUST_PROXY must be an integer of 0 or more"))
		}
		c.TrustProxy = n
	}
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is not set"))
	}
	provider, err := ParseAuthProvider(getenv("AUTH_PROVIDER"))
	if err != nil {
		errs = append(errs, err)
	}
	c.AuthProvider = provider
	c.Entra = ReadEntra(getenv)
	errs = append(errs, c.EntraProblems()...)
	for _, p := range c.ProductionProblems() {
		errs = append(errs, errors.New(p))
	}
	for _, p := range c.StagingProblems() {
		errs = append(errs, errors.New(p))
	}
	// 本番でまだ必須にしないもの（SPEC-11 の移行の途中）は、未設定のとき警告にする
	if c.IsProduction() {
		if !c.R2Enabled() {
			c.Warnings = append(c.Warnings, "R2_* is not set: attachments stay in the database (see docs/manual/admin for the R2 setup)")
		}
		if !c.POSEnabled() {
			c.Warnings = append(c.Warnings, "POS_PUBLIC_ORIGIN is not set: KOS does not show the link to the POS (services/pos)")
		}
		if !c.FilesEnabled() {
			c.Warnings = append(c.Warnings, "FILES_PUBLIC_ORIGIN is not set: attachments are served from the KOS host")
		}
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("not starting because the configuration is invalid: %w", errors.Join(errs...))
	}
	return c, nil
}

// ProductionProblems は本番の設定の誤りを返す（本番以外は検査しない）。
func (c *Config) ProductionProblems() []string {
	if !c.IsProduction() {
		return nil
	}
	var p []string
	if !strings.HasPrefix(c.AuthURL, "https://") {
		p = append(p, "AUTH_URL は https:// で始まる必要があります")
	}
	if c.AuthDevLogin {
		p = append(p, "AUTH_DEV_LOGIN must not be set in production")
	}
	if c.POSEnabled() && !strings.HasPrefix(c.POSPublicOrigin, "https://") {
		p = append(p, "POS_PUBLIC_ORIGIN は https:// で始まる必要があります")
	}
	return p
}

// StagingProblems はステージングの設定の誤りを返す（ステージング以外は検査しない）。
// 本番の URL のまま APP_ENV=staging にすると、誰でも管理者になれる開発用ログインが本番で開くので、起動させない。
func (c *Config) StagingProblems() []string {
	if !c.IsStaging() {
		return nil
	}
	if u, err := url.Parse(c.AuthURL); err != nil || !isStagingURL(u) {
		return []string{"APP_ENV=staging requires AUTH_URL to be https:// with a host whose first label ends with -staging (e.g. https://system-staging.nara-kosensai.com)"}
	}
	return nil
}

// IsStagingOrigin は、ステージングの公開の origin（https で、ホスト名の先頭が …-staging）かを返す。
func IsStagingOrigin(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && isStagingURL(u)
}

// isStagingURL は、ステージングの公開 URL（https で、ホスト名の先頭が …-staging）かを返す。
func isStagingURL(u *url.URL) bool {
	label, _, _ := strings.Cut(u.Hostname(), ".")
	return u.Scheme == "https" && strings.HasSuffix(label, "-staging")
}

func def(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

// isLoopbackHost は開発の localhost 系かを返す。
func isLoopbackHost(h string) bool {
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}
