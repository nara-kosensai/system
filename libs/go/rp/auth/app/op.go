package app

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"
)

// assertionType は private_key_jwt の client_assertion_type（RFC 7523）
const assertionType = "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"

// ErrOPUnavailable は Kosensai ID に届かない・応答がおかしいとき（503 にする）。
var ErrOPUnavailable = errors.New("auth: the identity provider is unavailable")

// OPConfig は RP の設定（KOS から見た Kosensai ID）。
type OPConfig struct {
	Issuer   string // ACCOUNTS_ISSUER（discovery の iss と一致すること）
	ClientID string // SYSTEM_OIDC_CLIENT_ID
	Key      *ecdsa.PrivateKey
	KeyID    string
	HTTP     *http.Client
	Timeout  time.Duration
}

// OP は Kosensai ID（OpenID Provider）との通信。discovery は初めて使うときに行う（起動の順番に依らない）。
type OP struct {
	cfg OPConfig

	mu       sync.Mutex
	provider *oidc.Provider
	par      string // pushed_authorization_request_endpoint
	endSess  string // end_session_endpoint
	verifier *oidc.IDTokenVerifier
}

// NewOP は OP の通信を作る（discovery はまだしない）。
func NewOP(cfg OPConfig) *OP {
	if cfg.Timeout == 0 {
		cfg.Timeout = 10 * time.Second
	}
	return &OP{cfg: cfg}
}

// Verifier は ID トークン・ログアウトトークン・イベントの JWT の検証器（発行者・鍵の集合・ES256 だけ）。
func (o *OP) Verifier(ctx context.Context) (*oidc.IDTokenVerifier, error) {
	if err := o.discover(ctx); err != nil {
		return nil, err
	}
	return o.verifier, nil
}

// discover は discovery を読んで、エンドポイントと検証器を作る（一度だけ成功すれば覚える）。
func (o *OP) discover(ctx context.Context) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.provider != nil {
		return nil
	}
	if o.cfg.Issuer == "" {
		return fmt.Errorf("%w: ACCOUNTS_ISSUER is not set", ErrOPUnavailable)
	}
	ctx = oidc.ClientContext(ctx, o.httpClient())
	p, err := oidc.NewProvider(ctx, o.cfg.Issuer)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrOPUnavailable, err)
	}
	var extra struct {
		PAR     string `json:"pushed_authorization_request_endpoint"`
		EndSess string `json:"end_session_endpoint"`
	}
	if err := p.Claims(&extra); err != nil {
		return fmt.Errorf("%w: %v", ErrOPUnavailable, err)
	}
	if extra.PAR == "" || extra.EndSess == "" {
		return fmt.Errorf("%w: the discovery document has no PAR or end_session endpoint", ErrOPUnavailable)
	}
	o.provider, o.par, o.endSess = p, extra.PAR, extra.EndSess
	o.verifier = p.Verifier(&oidc.Config{ClientID: o.cfg.ClientID, SupportedSigningAlgs: []string{"ES256"}})
	return nil
}

func (o *OP) httpClient() *http.Client {
	if o.cfg.HTTP != nil {
		return o.cfg.HTTP
	}
	return &http.Client{Timeout: o.cfg.Timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// clientAssertion は private_key_jwt の assertion（iss = sub = client_id・aud = issuer・短い期限・jti）。
func (o *OP) clientAssertion(now time.Time) (string, error) {
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: &jose.JSONWebKey{Key: o.cfg.Key, KeyID: o.cfg.KeyID}}, nil)
	if err != nil {
		return "", err
	}
	claims := jwt.Claims{Issuer: o.cfg.ClientID, Subject: o.cfg.ClientID, Audience: jwt.Audience{o.cfg.Issuer},
		IssuedAt: jwt.NewNumericDate(now), Expiry: jwt.NewNumericDate(now.Add(2 * time.Minute)), ID: uuid.NewString()}
	return jwt.Signed(signer).Claims(claims).Serialize()
}

// PushAuthRequest は認可要求を PAR に送り、request_uri を受ける（機密のクライアントは PAR が必須。06-FR-03）。
func (o *OP) PushAuthRequest(ctx context.Context, params url.Values, now time.Time) (string, error) {
	if err := o.discover(ctx); err != nil {
		return "", err
	}
	assertion, err := o.clientAssertion(now)
	if err != nil {
		return "", err
	}
	form := url.Values{}
	for k, v := range params {
		form[k] = v
	}
	form.Set("client_id", o.cfg.ClientID)
	form.Set("client_assertion_type", assertionType)
	form.Set("client_assertion", assertion)
	var out struct {
		RequestURI string `json:"request_uri"`
	}
	if err := o.postForm(ctx, o.par, form, &out); err != nil {
		return "", err
	}
	if out.RequestURI == "" {
		return "", fmt.Errorf("%w: no request_uri", ErrOPUnavailable)
	}
	return out.RequestURI, nil
}

// AuthorizeURL は認可の画面の URL（PAR の request_uri を使う）。
func (o *OP) AuthorizeURL(requestURI string) (string, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.provider == nil {
		return "", ErrOPUnavailable
	}
	u, err := url.Parse(o.provider.Endpoint().AuthURL)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("client_id", o.cfg.ClientID)
	q.Set("request_uri", requestURI)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// TokenResponse は token の応答のうち、使うもの。
type TokenResponse struct {
	IDToken string `json:"id_token"`
}

// Exchange は認可コードを ID トークンに替える（PKCE の verifier と redirect_uri を送る）。
func (o *OP) Exchange(ctx context.Context, code, verifier, redirectURI string, now time.Time) (string, error) {
	if err := o.discover(ctx); err != nil {
		return "", err
	}
	assertion, err := o.clientAssertion(now)
	if err != nil {
		return "", err
	}
	form := url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {verifier},
		"redirect_uri": {redirectURI}, "client_id": {o.cfg.ClientID},
		"client_assertion_type": {assertionType}, "client_assertion": {assertion},
	}
	var out TokenResponse
	if err := o.postForm(ctx, o.tokenURL(), form, &out); err != nil {
		return "", err
	}
	if out.IDToken == "" {
		return "", fmt.Errorf("%w: no id_token", ErrOPUnavailable)
	}
	return out.IDToken, nil
}

func (o *OP) tokenURL() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.provider.Endpoint().TokenURL
}

// EndSessionURL は Kosensai ID のログアウトの URL（id_token_hint と戻り先）。
func (o *OP) EndSessionURL(idTokenHint, postLogoutRedirect string) (string, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.endSess == "" {
		return "", ErrOPUnavailable
	}
	u, err := url.Parse(o.endSess)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("id_token_hint", idTokenHint)
	q.Set("client_id", o.cfg.ClientID)
	q.Set("post_logout_redirect_uri", postLogoutRedirect)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// postForm は form を POST して、JSON の応答を out に読む（2xx 以外はエラー）。
func (o *OP) postForm(ctx context.Context, endpoint string, form url.Values, out any) error {
	ctx, cancel := context.WithTimeout(ctx, o.cfg.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := o.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrOPUnavailable, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		// OAuth の誤りの種類（invalid_scope など）だけを残す。説明や値は残さない
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(b, &e)
		if len(e.Error) > 64 {
			e.Error = e.Error[:64]
		}
		return fmt.Errorf("%w: status %d %s", ErrOPUnavailable, resp.StatusCode, e.Error)
	}
	return json.Unmarshal(b, out)
}

// randomToken は n バイトの乱数を base64url にする。
func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// s256 は PKCE の code_challenge（S256）。
func s256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
