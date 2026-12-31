// Package client は KOS（services/system）から Kosensai ID（accounts）の内部 API を呼ぶ口。
// サービスの token は client_credentials + private_key_jwt で取り、期限の前に取り直す（KOSENSAI_ID_PLAN.md §4）。
package client

import (
	"bytes"
	"context"
	"crypto/ecdsa"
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

// KOS が accounts の内部 API で使うスコープ（それぞれ別の token。KOSENSAI_ID_PLAN.md §4）
const (
	ScopeProvision = "accounts:account.provision" // 人の作成・更新・停止・退会・登録の招待
)

const assertionType = "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"

// 呼び出しの結果のエラー（呼び出し側が判断する）
var (
	ErrNotFound    = errors.New("accounts: not found")
	ErrConflict    = errors.New("accounts: conflict")
	ErrUnavailable = errors.New("accounts: unavailable")
	ErrRejected    = errors.New("accounts: rejected")
)

// Config は service クライアントの設定。
type Config struct {
	Issuer   string // ACCOUNTS_ISSUER（discovery と aud）
	BaseURL  string // ACCOUNTS_INTERNAL_URL（…/api/v1）。空なら Issuer + /api/v1
	ClientID string // SYSTEM_SERVICE_CLIENT_ID
	Key      *ecdsa.PrivateKey
	KeyID    string
	HTTP     *http.Client
}

// Client は accounts の内部 API の呼び出し口。
type Client struct {
	cfg Config

	mu       sync.Mutex
	tokenURL string
	tokens   map[string]cachedToken // スコープごと
}

type cachedToken struct {
	token   string
	expires time.Time
}

// New は Client を作る（discovery と token は最初の呼び出しで行う）。
func New(cfg Config) *Client {
	if cfg.BaseURL == "" {
		cfg.BaseURL = strings.TrimRight(cfg.Issuer, "/") + "/api/v1"
	}
	return &Client{cfg: cfg}
}

func (c *Client) httpClient() *http.Client {
	if c.cfg.HTTP != nil {
		return c.cfg.HTTP
	}
	return &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// assertion は private_key_jwt の assertion（aud = issuer）。
func (c *Client) assertion(now time.Time) (string, error) {
	if c.cfg.Key == nil {
		return "", fmt.Errorf("%w: SYSTEM_SERVICE_KEY is not set", ErrUnavailable)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: &jose.JSONWebKey{Key: c.cfg.Key, KeyID: c.cfg.KeyID}}, nil)
	if err != nil {
		return "", err
	}
	claims := jwt.Claims{Issuer: c.cfg.ClientID, Subject: c.cfg.ClientID, Audience: jwt.Audience{c.cfg.Issuer},
		IssuedAt: jwt.NewNumericDate(now), Expiry: jwt.NewNumericDate(now.Add(2 * time.Minute)), ID: uuid.NewString()}
	return jwt.Signed(signer).Claims(claims).Serialize()
}

// bearer はスコープのサービスの token（キャッシュ。期限の30秒前に取り直す）。
func (c *Client) bearer(ctx context.Context, scope string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if t, ok := c.tokens[scope]; ok && now.Before(t.expires.Add(-30*time.Second)) {
		return t.token, nil
	}
	if c.tokenURL == "" {
		ctx2 := oidc.ClientContext(ctx, c.httpClient())
		p, err := oidc.NewProvider(ctx2, c.cfg.Issuer)
		if err != nil {
			return "", fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
		c.tokenURL = p.Endpoint().TokenURL
	}
	a, err := c.assertion(now)
	if err != nil {
		return "", err
	}
	form := url.Values{"grant_type": {"client_credentials"}, "scope": {scope}, "client_id": {c.cfg.ClientID},
		"client_assertion_type": {assertionType}, "client_assertion": {a}}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := c.do(ctx, http.MethodPost, c.tokenURL, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()), "", &out); err != nil {
		return "", err
	}
	if out.AccessToken == "" {
		return "", fmt.Errorf("%w: no access_token", ErrUnavailable)
	}
	if c.tokens == nil {
		c.tokens = map[string]cachedToken{}
	}
	c.tokens[scope] = cachedToken{token: out.AccessToken, expires: now.Add(time.Duration(out.ExpiresIn) * time.Second)}
	return out.AccessToken, nil
}

// do は1回の要求。2xx なら out を読む。それ以外は、種類に応じたエラー。
func (c *Client) do(ctx context.Context, method, endpoint, ctype string, body io.Reader, bearer string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return err
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return ErrNotFound
	case resp.StatusCode == http.StatusConflict:
		return fmt.Errorf("%w: %s", ErrConflict, problemTitle(b))
	case resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests:
		return fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return fmt.Errorf("%w: status %d %s", ErrRejected, resp.StatusCode, problemTitle(b))
	}
	if out == nil || len(b) == 0 {
		return nil
	}
	return json.Unmarshal(b, out)
}

func problemTitle(b []byte) string {
	var p struct {
		Title string `json:"title"`
	}
	_ = json.Unmarshal(b, &p)
	return p.Title
}

// Provision は人を作るか、メールと表示名を更新する（PUT）。作ったら created。
func (c *Client) Provision(ctx context.Context, id uuid.UUID, email, displayName string) (bool, error) {
	tok, err := c.bearer(ctx, ScopeProvision)
	if err != nil {
		return false, err
	}
	body, _ := json.Marshal(map[string]string{"email": email, "displayName": displayName})
	var out struct {
		Created bool `json:"created"`
	}
	err = c.do(ctx, http.MethodPut, c.cfg.BaseURL+"/internal/accounts/"+id.String(), "application/json", bytes.NewReader(body), tok, &out)
	return out.Created, err
}

// Suspend は人を停止する（KOS の要求）。
func (c *Client) Suspend(ctx context.Context, id uuid.UUID) error {
	return c.post(ctx, id, "suspend")
}

// Activate は停止を解く（KOS の要求）。
func (c *Client) Activate(ctx context.Context, id uuid.UUID) error {
	return c.post(ctx, id, "activate")
}

func (c *Client) post(ctx context.Context, id uuid.UUID, action string) error {
	tok, err := c.bearer(ctx, ScopeProvision)
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, c.cfg.BaseURL+"/internal/accounts/"+id.String()+"/"+action, "", nil, tok, nil)
}

// WithdrawAccount は人を Kosensai ID で退会させる（匿名化・資格情報と連携と割り当ての削除。冪等。accounts:account.provision）。
// Kosensai ID に人がいなければ ErrNotFound（呼び出し側は、退会済みとして扱ってよい）。
func (c *Client) WithdrawAccount(ctx context.Context, id uuid.UUID) error {
	tok, err := c.bearer(ctx, ScopeProvision)
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, c.cfg.BaseURL+"/internal/accounts/"+id.String()+"/withdraw", "", nil, tok, nil)
}

// PutRetained は KOS が「次の年度もまだ使う」と考える人の一覧を、全体で置き換える（accounts:account.provision。03-FR-72）。
// accounts は、この一覧が48時間より古いときは休眠を行わない。空の一覧は accounts が受けないので、送らない。
func (c *Client) PutRetained(ctx context.Context, generatedAt time.Time, personIDs []uuid.UUID) error {
	tok, err := c.bearer(ctx, ScopeProvision)
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(personIDs))
	for _, id := range personIDs {
		ids = append(ids, id.String())
	}
	body, err := json.Marshal(map[string]any{"generatedAt": generatedAt.UTC().Format(time.RFC3339), "personIds": ids})
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodPut, c.cfg.BaseURL+"/internal/accounts/retained", "application/json", bytes.NewReader(body), tok, nil)
}
