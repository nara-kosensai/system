package config

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// 認証の提供元（AUTH_PROVIDER）。accounts は今の Kosensai ID（既定）、entra は Microsoft Entra ID に直接つなぐ。
const (
	AuthProviderAccounts = "accounts"
	AuthProviderEntra    = "entra"
	// DefaultEntraAuthority は Microsoft Entra ID の既定の authority（AUTH_MICROSOFT_ENTRA_ID_AUTHORITY）
	DefaultEntraAuthority = "https://login.microsoftonline.com"
)

// ParseAuthProvider は AUTH_PROVIDER の値を検査する（空は accounts）。他の値は起動時エラー。
func ParseAuthProvider(v string) (string, error) {
	switch v {
	case "", AuthProviderAccounts:
		return AuthProviderAccounts, nil
	case AuthProviderEntra:
		return AuthProviderEntra, nil
	}
	return "", fmt.Errorf("AUTH_PROVIDER must be %q or %q", AuthProviderAccounts, AuthProviderEntra)
}

// EntraSettings は Microsoft Entra ID に直接つなぐときの設定（KOS と POS が共用する）。
// ClientSecret は表示・ログ・エラーに出さない（String と GoString で隠す）。
type EntraSettings struct {
	ClientID     string   // AUTH_MICROSOFT_ENTRA_ID_ID（アプリ登録の Application (client) ID）
	ClientSecret string   // AUTH_MICROSOFT_ENTRA_ID_SECRET（クライアントシークレット）
	Authority    string   // AUTH_MICROSOFT_ENTRA_ID_AUTHORITY（既定 https://login.microsoftonline.com）
	TenantIDs    []string // ALLOWED_TENANT_IDS（学校のテナント。ちょうど1つの GUID）
	EmailDomains []string // ALLOWED_EMAIL_DOMAINS（許可するメールのドメイン。1つ以上）
}

// String は secret を隠した表示にする。
func (e EntraSettings) String() string {
	return fmt.Sprintf("EntraSettings{ClientID:%q ClientSecret:<redacted> Authority:%q TenantIDs:%d EmailDomains:%d}",
		e.ClientID, e.Authority, len(e.TenantIDs), len(e.EmailDomains))
}

// GoString は %#v でも secret を隠す。
func (e EntraSettings) GoString() string { return e.String() }

var guidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

var domainPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// IsGUID は値が GUID（8-4-4-4-12 の16進）かを返す。
func IsGUID(s string) bool { return guidPattern.MatchString(s) }

// ReadEntra は環境変数（getenv）から Entra の設定を読む（検査はしない。Problems で検査する）。
// ALLOWED_TENANT_IDS と ALLOWED_EMAIL_DOMAINS は、カンマで区切り、前後の空白を除き、空の要素は捨てる。
func ReadEntra(getenv func(string) string) EntraSettings {
	return EntraSettings{
		ClientID:     getenv("AUTH_MICROSOFT_ENTRA_ID_ID"),
		ClientSecret: getenv("AUTH_MICROSOFT_ENTRA_ID_SECRET"),
		Authority:    strings.TrimRight(def(getenv("AUTH_MICROSOFT_ENTRA_ID_AUTHORITY"), DefaultEntraAuthority), "/"),
		TenantIDs:    splitList(getenv("ALLOWED_TENANT_IDS")),
		EmailDomains: splitList(getenv("ALLOWED_EMAIL_DOMAINS")),
	}
}

func splitList(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Problems は Entra の設定の誤りを返す（全環境で必須の検査）。
// 本番以外では、authority を loopback の http にできる（試験・開発の偽の Entra 用）。
// メッセージには変数の名前だけを入れ、値（secret を含む）は入れない。
func (e EntraSettings) Problems(production bool) []error {
	var errs []error
	if e.ClientID == "" {
		errs = append(errs, errors.New("AUTH_MICROSOFT_ENTRA_ID_ID is required when AUTH_PROVIDER=entra"))
	}
	if e.ClientSecret == "" {
		errs = append(errs, errors.New("AUTH_MICROSOFT_ENTRA_ID_SECRET is required when AUTH_PROVIDER=entra"))
	}
	if !validAuthority(e.Authority, production) {
		errs = append(errs, errors.New("AUTH_MICROSOFT_ENTRA_ID_AUTHORITY must be an https:// origin (http:// is allowed only for localhost in development)"))
	}
	switch {
	case len(e.TenantIDs) != 1:
		errs = append(errs, errors.New("ALLOWED_TENANT_IDS must contain exactly one tenant ID when AUTH_PROVIDER=entra"))
	case !IsGUID(e.TenantIDs[0]):
		errs = append(errs, errors.New("ALLOWED_TENANT_IDS must be a GUID (the school's Microsoft Entra tenant ID)"))
	}
	if len(e.EmailDomains) == 0 {
		errs = append(errs, errors.New("ALLOWED_EMAIL_DOMAINS must contain at least one domain when AUTH_PROVIDER=entra"))
	}
	for _, d := range e.EmailDomains {
		if !domainPattern.MatchString(strings.ToLower(d)) {
			errs = append(errs, errors.New("ALLOWED_EMAIL_DOMAINS contains a value that is not a domain name"))
			break
		}
	}
	return errs
}

// NormalizedTenantIDs は、テナントを小文字の GUID にして返す（検査が済んでから使う）。
func (e EntraSettings) NormalizedTenantIDs() []string {
	out := make([]string, 0, len(e.TenantIDs))
	for _, t := range e.TenantIDs {
		out = append(out, strings.ToLower(t))
	}
	return out
}

// NormalizedDomains は、ドメインを小文字にして返す。
func (e EntraSettings) NormalizedDomains() []string {
	out := make([]string, 0, len(e.EmailDomains))
	for _, d := range e.EmailDomains {
		out = append(out, strings.ToLower(d))
	}
	return out
}

// validAuthority は authority が、origin だけの https（本番）か、開発の loopback の http かを確かめる。
func validAuthority(raw string, production bool) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return false
	}
	switch u.Scheme {
	case "https":
		return true
	case "http":
		return !production && isLoopbackHost(u.Hostname())
	}
	return false
}

// EntraEnabled は Entra に直接つなぐかを返す。
func (c *Config) EntraEnabled() bool { return c.AuthProvider == AuthProviderEntra }

// CheckAuthProvider は、AUTH_PROVIDER が entra のときの Entra の設定の誤りを返す（accounts のときは何もしない）。
// KOS と POS が同じ検査を使う（両方で、同じ条件で起動を止める）。
func CheckAuthProvider(provider string, e EntraSettings, production bool) []error {
	if provider != AuthProviderEntra {
		return nil
	}
	return e.Problems(production)
}

// EntraProblems は CheckAuthProvider を、この設定で行う。
func (c *Config) EntraProblems() []error {
	return CheckAuthProvider(c.AuthProvider, c.Entra, c.IsProduction())
}
