// Package cloudflare は Cloudflare Access の Rule group を書き換える（SPEC-26）。
package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/stagingaccess/app"
	"github.com/fumikun/hr/services/system/internal/stagingaccess/domain"
)

// nobody は、誰も入れないグループに入れる宛先。空の include を受けるかが API の文書にないため、
// 実在しないアドレス（.invalid は RFC 2606 の予約）を一つ入れる。
const nobody = "nobody@kos.invalid"

// Client は app.AccessList の実装。
type Client struct {
	BaseURL   string // https://api.cloudflare.com/client/v4
	AccountID string
	Token     string // API トークン（Rule group の読み書きだけ）
	HTTP      *http.Client
}

var _ app.AccessList = (*Client)(nil)

// New は Client を作る。DB の鍵を持ったまま呼ぶので、待つ時間を短く限る。
func New(baseURL, accountID, token string) *Client {
	return &Client{BaseURL: baseURL, AccountID: accountID, Token: token, HTTP: &http.Client{Timeout: 5 * time.Second,
		// トークンを別の場所へ送らない
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// group は書き換えのときに引き継ぐ項目（PUT は全体の置き換えとみなす）。include は KOS が決める。
type group struct {
	Name    string            `json:"name"`
	Include []json.RawMessage `json:"include"`
	Exclude []json.RawMessage `json:"exclude"`
	Require []json.RawMessage `json:"require"`
}

type emailRule struct {
	Email struct {
		Email string `json:"email"`
	} `json:"email"`
}

// Replace は、Rule group の include を emails だけにする。名前と exclude・require は変えない。
func (c *Client) Replace(ctx context.Context, id uuid.UUID, emails []string) error {
	var g group
	if err := c.call(ctx, http.MethodGet, id, nil, &g); err != nil {
		return err
	}
	if len(emails) == 0 {
		emails = []string{nobody}
	}
	g.Include = make([]json.RawMessage, 0, len(emails))
	for _, e := range emails {
		var r emailRule
		r.Email.Email = e
		b, err := json.Marshal(r)
		if err != nil {
			return err
		}
		g.Include = append(g.Include, b)
	}
	if g.Exclude == nil {
		g.Exclude = []json.RawMessage{}
	}
	if g.Require == nil {
		g.Require = []json.RawMessage{}
	}
	return c.call(ctx, http.MethodPut, id, g, nil)
}

func (c *Client) call(ctx context.Context, method string, id uuid.UUID, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	u := c.BaseURL + "/accounts/" + url.PathEscape(c.AccountID) + "/access/groups/" + id.String()
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return &app.SyncError{Kind: domain.FailUnavailable, Err: err}
	}
	defer func() { _ = res.Body.Close() }()
	var env struct {
		Success bool `json:"success"`
		Errors  []struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
		Result json.RawMessage `json:"result"`
	}
	decErr := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&env)
	if res.StatusCode != http.StatusOK || decErr != nil || !env.Success {
		kind := domain.FailUnavailable
		switch res.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			kind = domain.FailAuth
		case http.StatusNotFound:
			kind = domain.FailNotFound
		}
		// 誤りの文には宛先（メール）が入りうるので、番号だけを残す
		codes := make([]int, 0, len(env.Errors))
		for _, e := range env.Errors {
			codes = append(codes, e.Code)
		}
		return &app.SyncError{Kind: kind, Err: fmt.Errorf("cloudflare: %s access group: status %d, codes %v", method, res.StatusCode, codes)}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(env.Result, out); err != nil {
		return &app.SyncError{Kind: domain.FailUnavailable, Err: errors.Join(errors.New("cloudflare: unexpected result"), err)}
	}
	return nil
}
