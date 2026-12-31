// Package domain は OpenID Connect の Provider の規則（SPEC-06）。標準ライブラリだけを使う。
package domain

import (
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"
)

// スコープ（06 §4-3）
const (
	ScopeOpenID        = "openid"
	ScopeProfile       = "profile"
	ScopeEmail         = "email"
	ScopeRoles         = "kosensai:roles"
	ScopeOrgs          = "kosensai:orgs"
	ScopeEdition       = "kosensai:edition"
	ScopeFederations   = "kosensai:federations" // 連携している外部のアカウントの提供元の名前（["microsoft"]。ID は出さない）
	ScopeOfflineAccess = "offline_access"       // リフレッシュトークンを出す（06-FR-13）
	AuthMethodBasic    = "client_secret_basic"
	AuthMethodJWT      = "private_key_jwt" // 登録した JWKS の鍵で署名した assertion（06-FR-08）
	AuthMethodNone     = "none"
	KindConfidential   = "confidential"
	KindPublic         = "public"
	SubjectPublic      = "public"   // 人の UUID をそのまま sub にする（内部のアプリだけ。06-FR-11）
	SubjectPairwise    = "pairwise" // クライアントのセクターごとの仮名（既定。06-FR-11）
	// サービスどうしの呼び出し（client_credentials）のスコープ。service クライアントだけが持てる（Kosensai ID の内部 API）
	ScopeBuddycomSync = "accounts:buddycom.sync"
	ScopeBuddycomRead = "accounts:buddycom.read"
	// KOS（services/system）からの人の作成・更新・登録の招待・停止・再開（内部 API）
	ScopeAccountProvision = "accounts:account.provision"
	// ServiceAudience は内部 API のアクセストークンの aud
	ServiceAudience = "accounts-internal"
)

// ServiceScopes は service クライアントに登録してよいスコープ（それ以外は登録できない）。
var ServiceScopes = []string{ScopeBuddycomSync, ScopeBuddycomRead, ScopeAccountProvision}

// IsServiceScope は内部 API のスコープか。
func IsServiceScope(s string) bool { return slices.Contains(ServiceScopes, s) }

// SupportedScopes は Provider が扱うスコープ。登録にないものは、ここにあっても要求には出さない（06-FR-20）。
var SupportedScopes = []string{ScopeOpenID, ScopeProfile, ScopeEmail, ScopeRoles, ScopeOrgs, ScopeEdition, ScopeFederations, ScopeOfflineAccess}

// ForbiddenClaims は、どのスコープでも出してはいけないクレーム（06-FR-21）。
var ForbiddenClaims = []string{"student_number", "phone_number", "phone", "health", "health_info", "address"}

// アクセストークンの有効期間の上限と下限（06-FR-12 は10分。クライアントごとに短くはできる）
const (
	MaxAccessTokenTTL = 10 * time.Minute
	MinAccessTokenTTL = time.Minute
)

// ErrInvalidClient は登録の内容が規則に反するとき。
var ErrInvalidClient = errors.New("oidc: invalid client")

// Client は登録されたクライアント（06-FR-51）。
type Client struct {
	ID                     string
	Name                   string
	LogoURL                string
	Kind                   string
	FirstParty             bool
	RedirectURIs           []string
	PostLogoutRedirectURIs []string
	BackchannelLogoutURI   string
	AllowedScopes          []string
	SubjectType            string
	SectorID               string
	AuthMethod             string
	HasSecret              bool
	JWKS                   []byte // private_key_jwt の公開鍵（JWK Set）。ほかの方式では nil
	RequirePAR             bool   // 機密は PAR を必須にする（06-FR-03）
	AllowedResources       []string
	// Service はサービスどうしの呼び出しのクライアント（client_credentials。private_key_jwt の機密だけ）
	Service        bool
	FedCMOrigins   []string
	AccessTokenTTL time.Duration
	DisabledAt     *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Disabled は止めているクライアントかを返す。止めているものは認可も発行もしない。
func (c Client) Disabled() bool { return c.DisabledAt != nil }

// PublicSubject は人の UUID を sub にしてよいか（内部のアプリで、登録が public のとき。06-FR-11）。
// first_party でなければ、登録の subject_type が public でも仮名にする。
func (c Client) PublicSubject() bool { return c.FirstParty && c.SubjectType == SubjectPublic }

// ResourceAllowed はリソース（RFC 8707）が登録で許されているかを返す。
func (c Client) ResourceAllowed(r string) bool { return slices.Contains(c.AllowedResources, r) }

// AllowsScope は登録のスコープに含まれるかを返す。openid は登録がなくても要求できる（ID トークンの前提）。
func (c Client) AllowsScope(s string) bool {
	return s == ScopeOpenID || slices.Contains(c.AllowedScopes, s)
}

// ClientInput は登録・変更の中身（管理者が入力する）。
type ClientInput struct {
	ID                     string
	Name                   string
	LogoURL                string
	Kind                   string
	FirstParty             bool
	RedirectURIs           []string
	PostLogoutRedirectURIs []string
	BackchannelLogoutURI   string
	AllowedScopes          []string
	AuthMethod             string          // 機密だけ。空なら client_secret_basic
	JWKS                   json.RawMessage // private_key_jwt の公開鍵（JWK Set）
	AllowedResources       []string
	FedCMOrigins           []string
	AccessTokenTTL         time.Duration
	Disabled               bool
	Service                bool // 作るときだけ決まる（変更では変えない）
}

// ValidateInput は登録の内容を確かめる。redirect_uri は完全一致で比べるので、ワイルドカードは許さない（06-FR-04）。
// http は localhost（開発用）だけ。
func ValidateInput(in ClientInput) error {
	if !validID(in.ID) {
		return bad("client id must be 1-64 characters of a-z, 0-9, '-' or '_'")
	}
	if n := len([]rune(strings.TrimSpace(in.Name))); n == 0 || n > 100 {
		return bad("name must be 1-100 characters")
	}
	if in.Kind != KindConfidential && in.Kind != KindPublic {
		return bad("kind must be confidential or public")
	}
	if len(in.RedirectURIs) == 0 {
		return bad("at least one redirect_uri is required")
	}
	for _, u := range in.RedirectURIs {
		if err := checkRedirect(u); err != nil {
			return err
		}
	}
	for _, o := range in.FedCMOrigins {
		if err := checkOrigin(o); err != nil {
			return err
		}
	}
	for _, u := range in.PostLogoutRedirectURIs {
		if err := checkRedirect(u); err != nil {
			return err
		}
	}
	if in.BackchannelLogoutURI != "" {
		// https だけ（開発用のローカルホストの http は許す。06-FR-41）
		if err := checkRedirect(in.BackchannelLogoutURI); err != nil {
			return bad("back-channel logout uri must be https (or http for localhost): " + in.BackchannelLogoutURI)
		}
	}
	if in.LogoURL != "" {
		if err := checkURL(in.LogoURL, false); err != nil {
			return err
		}
	}
	for _, s := range in.AllowedScopes {
		// サービスのスコープは service クライアントだけ（人の要求では出ない。FilterScopes は SupportedScopes で絞る）
		if !slices.Contains(SupportedScopes, s) && !(in.Service && IsServiceScope(s)) {
			return bad("unsupported scope " + s)
		}
	}
	if !in.Service && !slices.Contains(in.AllowedScopes, ScopeOpenID) {
		return bad("openid must be among the allowed scopes")
	}
	if in.AccessTokenTTL < MinAccessTokenTTL || in.AccessTokenTTL > MaxAccessTokenTTL {
		return bad("access token ttl must be between 1 and 10 minutes")
	}
	if in.Kind == KindPublic && in.AuthMethod != "" && in.AuthMethod != AuthMethodNone {
		return bad("a public client has no client authentication (auth method none)")
	}
	if in.Kind == KindConfidential {
		switch in.AuthMethod {
		case "", AuthMethodBasic:
		case AuthMethodJWT:
			if len(in.JWKS) == 0 {
				return bad("private_key_jwt needs jwks")
			}
		default:
			return bad("auth method must be client_secret_basic or private_key_jwt for a confidential client")
		}
	}
	for _, r := range in.AllowedResources {
		if err := checkRedirect(r); err != nil {
			return bad("resource must be an absolute https URI without a fragment: " + r)
		}
	}
	if in.Service {
		if in.Kind != KindConfidential || in.AuthMethod != AuthMethodJWT {
			return bad("a service client must be confidential and use private_key_jwt")
		}
		for _, s := range in.AllowedScopes {
			if !IsServiceScope(s) {
				return bad("a service client may only use the accounts:buddycom scopes: " + s)
			}
		}
	} else {
		for _, s := range in.AllowedScopes {
			if IsServiceScope(s) {
				return bad("the accounts:buddycom scopes are only for a service client: " + s)
			}
		}
	}
	return nil
}

// ResolveAuthMethod は登録の認証方式を決める。公開は none。機密は、指定がなければ client_secret_basic。
func ResolveAuthMethod(kind, requested string) string {
	if kind != KindConfidential {
		return AuthMethodNone
	}
	if requested == "" {
		return AuthMethodBasic
	}
	return requested
}

// ConsentCovers は、同意で許したスコープが今回の要求を全部含むかを返す（06-FR-30。スコープが増えたら真ではない）。
func ConsentCovers(granted, requested []string) bool {
	for _, s := range requested {
		if !slices.Contains(granted, s) {
			return false
		}
	}
	return true
}

// AuthMethodFor は種類から認証方式を決める（機密は client_secret_basic、公開は none）。
func AuthMethodFor(kind string) string {
	if kind == KindConfidential {
		return AuthMethodBasic
	}
	return AuthMethodNone
}

// FilterScopes は要求のスコープのうち、登録で許されたものだけを残す。登録外のものは黙って落とす（06-FR-20）。
// 重複は除き、要求の順を保つ。
func FilterScopes(c Client, requested []string) []string {
	out := make([]string, 0, len(requested))
	for _, s := range requested {
		if c.AllowsScope(s) && slices.Contains(SupportedScopes, s) && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// SectorFromRedirect は仮名 sub の部門の識別子（06-FR-11。フェーズ1では保存だけ）。最初の redirect_uri の host を使う。
func SectorFromRedirect(uris []string) string {
	if len(uris) == 0 {
		return ""
	}
	u, err := url.Parse(uris[0])
	if err != nil {
		return ""
	}
	return u.Host
}

// IsLocalhost は開発用の http を許すホストかを返す。
func IsLocalhost(host string) bool {
	h, _, err := net.SplitHostPort(host)
	if err != nil {
		h = host // ポートがない
	}
	h = strings.ToLower(strings.Trim(h, "[]"))
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}

func checkRedirect(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Fragment != "" || strings.Contains(raw, "*") {
		return bad("redirect uri must be an absolute URI without a fragment or wildcard: " + raw)
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !IsLocalhost(u.Host) {
			return bad("http is allowed only for localhost: " + raw)
		}
	default:
		return bad("redirect uri scheme must be https (or http for localhost): " + raw)
	}
	return nil
}

func checkURL(raw string, allowHTTP bool) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && !(allowHTTP && u.Scheme == "http")) {
		return bad("url must be https: " + raw)
	}
	return nil
}

// checkOrigin は FedCM の許可オリジン（07-FR-05）。scheme://host[:port] だけ（パス・末尾の / を許さない）。http は localhost だけ。
// CheckFedCMOrigins は FedCM の許可オリジンの一覧を確かめる（scheme://host[:port]。https か localhost の http）。
func CheckFedCMOrigins(origins []string) error {
	for _, o := range origins {
		if err := checkOrigin(o); err != nil {
			return err
		}
	}
	return nil
}

func checkOrigin(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" ||
		raw != u.Scheme+"://"+u.Host || u.Host != strings.ToLower(u.Host) || (u.Scheme != "https" && !(u.Scheme == "http" && IsLocalhost(u.Host))) {
		return bad("fedcm origin must be scheme://host[:port] (https, or http for localhost): " + raw)
	}
	return nil
}

func validID(s string) bool {
	if n := len(s); n == 0 || n > 64 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func bad(msg string) error { return errors.Join(ErrInvalidClient, errors.New(msg)) }
