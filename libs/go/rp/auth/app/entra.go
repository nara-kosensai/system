package app

import (
	"context"
	"crypto/rsa"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/fumikun/hr/libs/go/platform/config"
)

// Microsoft Entra ID に直接つなぐ（AUTH_PROVIDER=entra）。Kosensai ID を経由しない RP の経路。
// 手本は services/accounts/internal/identity/app/microsoft.go（import はしない）。

// entraScope はログインで求めるスコープ（Entra の OIDC の標準）
const entraScope = "openid profile email"

// photoScope は、プロフィール写真を取るときの要求のスコープ（Microsoft Graph の User.Read を足す）。
// ふつうのログインは entraScope だけを求める（User.Read を足すと、学校が同意を止めているときにログインできなくなるため）。
// 写真は別の操作（/api/v1/auth/photo）で、同意を取り直して求める。
const photoScope = "openid profile email User.Read"

// graphBase は Microsoft Graph の既定の URL（試験だけ EntraConfig.GraphURL で変える）
const graphBase = "https://graph.microsoft.com"

// maxPhotoBody は取り込む写真の上限（1 MiB。超えたら取らない。切り詰めはしない）
const maxPhotoBody = 1 << 20

// ErrNoPhoto は、Microsoft アカウントに写真が設定されていないこと（Graph の 404）
var ErrNoPhoto = errors.New("auth: no profile photo")

// entraProvider は、Entra のログインの提供元の名前（人の連携の値・Federations）
const entraProvider = "microsoft"

// jwksTTL は Entra の公開鍵の集合（JWKS）を覚える時間。知らない kid は、これより古いときだけ取り直す
const (
	jwksTTL        = time.Hour
	jwksRetryAfter = 5 * time.Minute
	maxJWKSBody    = 1 << 20
	maxTokenBody   = 1 << 20
)

// ErrEntraToken は、Entra の ID トークンが受けられないとき（署名・iss・aud・exp・tid・oid・nonce・ドメインなど）。
// 通信の失敗（ErrOPUnavailable）とは分ける。理由は、ログに出さないよう種類だけを持つ。
var ErrEntraToken = errors.New("auth: entra id token is not accepted")

// EntraConfig は Entra の設定（config.EntraSettings から作る）。
type EntraConfig struct {
	Authority    string   // https://login.microsoftonline.com（試験は loopback の偽）
	ClientID     string   // AUTH_MICROSOFT_ENTRA_ID_ID（aud）
	ClientSecret string   // AUTH_MICROSOFT_ENTRA_ID_SECRET（token の本文で送る。ログに出さない）
	TenantID     string   // 許可するテナント（ALLOWED_TENANT_IDS の一つ。GUID）
	EmailDomains []string // 許可するメールのドメイン（完全一致）
	HTTP         *http.Client
	Timeout      time.Duration
	// GraphURL は Microsoft Graph の URL（空なら https://graph.microsoft.com。試験だけ変える）
	GraphURL string
}

// NewEntraConfig は設定から EntraConfig を作る（config の検査が済んでいること）。
func NewEntraConfig(e config.EntraSettings) EntraConfig {
	return EntraConfig{
		Authority: e.Authority, ClientID: e.ClientID, ClientSecret: e.ClientSecret,
		TenantID: strings.ToLower(e.TenantIDs[0]), EmailDomains: e.NormalizedDomains(),
	}
}

// Entra は Microsoft Entra ID（学校のテナント）との通信と、ID トークンの検査。
type Entra struct {
	cfg EntraConfig

	mu      sync.Mutex
	keys    []jose.JSONWebKey
	keysAt  time.Time
	fetched time.Time
}

// NewEntra は Entra を作る（通信はしない）。
func NewEntra(cfg EntraConfig) (*Entra, error) {
	cfg.Authority = strings.TrimRight(cfg.Authority, "/")
	if cfg.Authority == "" || cfg.ClientID == "" || cfg.ClientSecret == "" || cfg.TenantID == "" || len(cfg.EmailDomains) == 0 {
		return nil, errors.New("auth: the Entra settings are incomplete")
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 10 * time.Second
	}
	cfg.GraphURL = strings.TrimRight(cfg.GraphURL, "/")
	if cfg.GraphURL == "" {
		cfg.GraphURL = graphBase
	}
	return &Entra{cfg: cfg}, nil
}

// tenantBase は、テナントの下の URL の基（{authority}/{tenant}）。
func (e *Entra) tenantBase() string { return e.cfg.Authority + "/" + e.cfg.TenantID }

// issuer は ID トークンの iss の完全な値（{authority}/{tid}/v2.0）。
func (e *Entra) issuer() string { return e.tenantBase() + "/v2.0" }

// AuthorizeURL は認可の URL を作る（PAR は使わない。params は push が作った要求の値）。
// スコープは params の scope が photoScope のときだけ写真のもの、それ以外は entraScope（ふつうのログイン）。
// 再認証（max_age がある）は prompt=login、ふつうのログインと招待は prompt=select_account。
// 写真の要求は prompt を付けない（同意を求めるのは Entra の画面に任せ、ログインの画面を重ねない）。
func (e *Entra) AuthorizeURL(params url.Values) string {
	scope := entraScope
	if params.Get("scope") == photoScope {
		scope = photoScope
	}
	q := url.Values{}
	q.Set("client_id", e.cfg.ClientID)
	q.Set("response_type", "code")
	q.Set("redirect_uri", params.Get("redirect_uri"))
	q.Set("scope", scope)
	q.Set("state", params.Get("state"))
	q.Set("nonce", params.Get("nonce"))
	q.Set("code_challenge", params.Get("code_challenge"))
	q.Set("code_challenge_method", "S256")
	switch {
	case scope == photoScope:
		// 写真の要求は prompt を付けない
		if hint := params.Get("login_hint"); hint != "" {
			q.Set("login_hint", hint)
		}
	case params.Get("max_age") != "":
		q.Set("prompt", "login")
		q.Set("max_age", params.Get("max_age"))
	default:
		q.Set("prompt", "select_account")
	}
	return e.tenantBase() + "/oauth2/v2.0/authorize?" + q.Encode()
}

// LogoutURL は Entra のログアウトの URL（id_token_hint は送らない。戻り先は登録されたもの）。
func (e *Entra) LogoutURL(postLogoutRedirect string) string {
	q := url.Values{}
	q.Set("post_logout_redirect_uri", postLogoutRedirect)
	return e.tenantBase() + "/oauth2/v2.0/logout?" + q.Encode()
}

// Exchange は認可コードを ID トークンに替える（PKCE の verifier と client secret を本文で送る）。
// 通信の失敗と応答の誤りは ErrOPUnavailable で包む。トークンや secret は、エラーにもログにも出さない。
func (e *Entra) Exchange(ctx context.Context, code, verifier, redirectURI string) (string, error) {
	t, err := e.exchange(ctx, code, verifier, redirectURI, entraScope)
	if err != nil {
		return "", err
	}
	return t.IDToken, nil
}

// entraTokens は token の応答のうち使うもの。AccessToken は写真の取得だけに使い、保存も記録もしない。
type entraTokens struct {
	IDToken     string
	AccessToken string
	Scope       string // 付与されたスコープ（空白の区切り）
}

// exchange は認可コードを、要求したスコープの token の応答に替える（scope は認可の要求と同じもの）。
func (e *Entra) exchange(ctx context.Context, code, verifier, redirectURI, scope string) (entraTokens, error) {
	form := url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier},
		"redirect_uri": {redirectURI}, "client_id": {e.cfg.ClientID}, "client_secret": {e.cfg.ClientSecret},
		"scope": {scope},
	}
	var out struct {
		IDToken     string `json:"id_token"`
		AccessToken string `json:"access_token"`
		Scope       string `json:"scope"`
	}
	if err := e.postForm(ctx, e.tenantBase()+"/oauth2/v2.0/token", form, &out); err != nil {
		return entraTokens{}, err
	}
	if out.IDToken == "" {
		return entraTokens{}, fmt.Errorf("%w: no id_token", ErrOPUnavailable)
	}
	return entraTokens{IDToken: out.IDToken, AccessToken: out.AccessToken, Scope: out.Scope}, nil
}

// Photo は Microsoft Graph から自分の写真（96x96・JPEG など）を取る。accessToken は photoScope の token。
// 写真がなければ ErrNoPhoto。通信の失敗と応答の誤りは ErrOPUnavailable で包む（トークンは出さない）。
// 上限（maxPhotoBody）を超えた写真は取らない（切り詰めない）。リダイレクトは追わない。
func (e *Entra) Photo(ctx context.Context, accessToken string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, e.timeout())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.cfg.GraphURL+"/v1.0/me/photos/96x96/$value", nil)
	if err != nil {
		return nil, fmt.Errorf("%w: the request to Microsoft Graph failed", ErrOPUnavailable)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := e.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: the request to Microsoft Graph failed", ErrOPUnavailable)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrNoPhoto
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("%w: Microsoft Graph status %d", ErrOPUnavailable, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxPhotoBody+1))
	if err != nil {
		return nil, fmt.Errorf("%w: reading the photo failed", ErrOPUnavailable)
	}
	if len(b) > maxPhotoBody {
		return nil, errors.New("auth: the profile photo is too large")
	}
	return b, nil
}

// EntraClaims は、検査を通った ID トークンの値（使うもの）。
type EntraClaims struct {
	Tenant   string   // tid（小文字の GUID。設定のテナントと一致する）
	OID      string   // oid（小文字の GUID。sub では代用しない）
	SID      string   // sid（なければ空）
	Email    string   // 小文字のメール（許可のドメインの一つ）
	Name     string   // name（表示名。なければ空）
	AMR      []string // amr（RFC 8176。"mfa" があれば多要素）
	AuthTime int64    // auth_time（なければ 0）
}

// entraToken は、ID トークンの本文の形（検査に使う項目）。
type entraToken struct {
	Iss      string          `json:"iss"`
	Aud      json.RawMessage `json:"aud"`
	Exp      int64           `json:"exp"`
	TID      string          `json:"tid"`
	OID      string          `json:"oid"`
	SID      string          `json:"sid"`
	Nonce    string          `json:"nonce"`
	Email    string          `json:"email"`
	Name     string          `json:"name"`
	AMR      []string        `json:"amr"`
	AuthTime int64           `json:"auth_time"`
}

// Verify は ID トークンを検査する。署名（RS256 だけ）・aud・exp・iss（完全一致）・tid（許可のテナント）・
// oid（GUID）・nonce（定数時間の比較）・email（許可のドメインの完全一致）を全部確かめる。
// 検査の誤りは ErrEntraToken で包み、通信の失敗は ErrOPUnavailable で包む。
func (e *Entra) Verify(ctx context.Context, raw, nonce string, now time.Time) (EntraClaims, error) {
	jws, err := jose.ParseSigned(raw, []jose.SignatureAlgorithm{jose.RS256})
	if err != nil || len(jws.Signatures) != 1 {
		return EntraClaims{}, rejected("not an RS256 JWT")
	}
	kid := jws.Signatures[0].Header.KeyID
	if kid == "" {
		return EntraClaims{}, rejected("no kid")
	}
	pub, err := e.signingKey(ctx, kid, now)
	if err != nil {
		return EntraClaims{}, err
	}
	payload, err := jws.Verify(pub)
	if err != nil {
		return EntraClaims{}, rejected("the signature is invalid")
	}
	var t entraToken
	if err := json.Unmarshal(payload, &t); err != nil {
		return EntraClaims{}, rejected("the claims are not valid JSON")
	}
	if !audContains(t.Aud, e.cfg.ClientID) || t.Exp == 0 || now.Unix() >= t.Exp {
		return EntraClaims{}, rejected("aud does not match, or the token has expired")
	}
	if t.Iss != e.issuer() {
		return EntraClaims{}, rejected("iss does not match")
	}
	tid := strings.ToLower(t.TID)
	if tid == "" || tid != e.cfg.TenantID {
		return EntraClaims{}, rejected("tid is not the allowed tenant")
	}
	oid := strings.ToLower(t.OID)
	if !config.IsGUID(oid) {
		return EntraClaims{}, rejected("oid is missing or not a GUID")
	}
	if nonce == "" || t.Nonce == "" || subtle.ConstantTimeCompare([]byte(t.Nonce), []byte(nonce)) != 1 {
		return EntraClaims{}, rejected("nonce does not match")
	}
	email := strings.ToLower(strings.TrimSpace(t.Email))
	if email == "" {
		return EntraClaims{}, rejected("email is missing (add the optional claim email to the ID token in the app registration, and check the user's mail attribute)")
	}
	if !e.domainAllowed(email) {
		return EntraClaims{}, rejected("the email domain is not in ALLOWED_EMAIL_DOMAINS")
	}
	return EntraClaims{Tenant: tid, OID: oid, SID: t.SID, Email: email, Name: strings.TrimSpace(t.Name),
		AMR: t.AMR, AuthTime: t.AuthTime}, nil
}

// rejected は、受けない理由を付けた ErrEntraToken（運用者がログで原因を調べるため。トークンやメールの値は入れない）。
func rejected(why string) error { return fmt.Errorf("%w: %s", ErrEntraToken, why) }

// domainAllowed は、メールの @ の後ろが許可のドメインと完全一致するかを返す（sub.example や evilexample は通さない）。
func (e *Entra) domainAllowed(email string) bool {
	at := strings.LastIndexByte(email, '@')
	if at <= 0 || at == len(email)-1 {
		return false
	}
	return slices.Contains(e.cfg.EmailDomains, email[at+1:])
}

// audContains は aud（文字列か配列）に client id が入っているかを返す。
func audContains(raw json.RawMessage, clientID string) bool {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return one == clientID
	}
	var many []string
	if json.Unmarshal(raw, &many) == nil {
		return slices.Contains(many, clientID)
	}
	return false
}

// signingKey は kid の RSA の公開鍵を返す。覚えた鍵になければ、古いときだけ取り直す（毎回取りに行かない）。
func (e *Entra) signingKey(ctx context.Context, kid string, now time.Time) (*rsa.PublicKey, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if k := e.findKey(kid, now); k != nil {
		return k, nil
	}
	if e.keys != nil && now.Sub(e.fetched) < jwksRetryAfter {
		return nil, ErrEntraToken
	}
	var set jose.JSONWebKeySet
	if err := e.getJSON(ctx, e.tenantBase()+"/discovery/v2.0/keys", &set); err != nil {
		return nil, err
	}
	e.keys, e.keysAt, e.fetched = set.Keys, now, now
	if k := e.findKey(kid, now); k != nil {
		return k, nil
	}
	return nil, ErrEntraToken
}

// findKey は覚えた鍵から kid の RSA の署名鍵を探す（期限の切れた集合は使わない）。
func (e *Entra) findKey(kid string, now time.Time) *rsa.PublicKey {
	if e.keys == nil || now.Sub(e.keysAt) >= jwksTTL {
		return nil
	}
	for _, k := range e.keys {
		if k.KeyID != kid || (k.Use != "" && k.Use != "sig") {
			continue
		}
		if pk, ok := k.Key.(*rsa.PublicKey); ok {
			return pk
		}
	}
	return nil
}

// httpClient は OP と同じ（タイムアウトあり・リダイレクトは追わない）。
func (e *Entra) httpClient() *http.Client {
	if e.cfg.HTTP != nil {
		return e.cfg.HTTP
	}
	return &http.Client{Timeout: e.cfg.Timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// postForm は form を POST して、JSON の応答を out に読む（2xx 以外は ErrOPUnavailable）。
func (e *Entra) postForm(ctx context.Context, endpoint string, form url.Values, out any) error {
	ctx, cancel := context.WithTimeout(ctx, e.timeout())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrOPUnavailable, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	return e.do(req, maxTokenBody, out)
}

// getJSON は GET して、JSON の応答を out に読む（2xx 以外は ErrOPUnavailable）。
func (e *Entra) getJSON(ctx context.Context, endpoint string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, e.timeout())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrOPUnavailable, err)
	}
	req.Header.Set("Accept", "application/json")
	return e.do(req, maxJWKSBody, out)
}

func (e *Entra) timeout() time.Duration {
	if e.cfg.Timeout <= 0 {
		return 10 * time.Second
	}
	return e.cfg.Timeout
}

func (e *Entra) do(req *http.Request, limit int64, out any) error {
	resp, err := e.httpClient().Do(req)
	if err != nil {
		// 接続の詳細（URL を含むことがある）は残さない
		return fmt.Errorf("%w: the request to Microsoft Entra ID failed", ErrOPUnavailable)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return fmt.Errorf("%w: reading the response failed", ErrOPUnavailable)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		// Entra の誤りの種類（invalid_grant など）だけを残す。説明や値は残さない
		var oe struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(b, &oe)
		if len(oe.Error) > 64 {
			oe.Error = oe.Error[:64]
		}
		return fmt.Errorf("%w: status %d %s", ErrOPUnavailable, resp.StatusCode, oe.Error)
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("%w: the response is not JSON", ErrOPUnavailable)
	}
	return nil
}
