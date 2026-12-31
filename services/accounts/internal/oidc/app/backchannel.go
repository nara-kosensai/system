package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
)

// Back-Channel Logout（OpenID Connect Back-Channel Logout 1.0。06-FR-41）の送信の上限の時間
const backchannelTimeout = 5 * time.Second

// backchannelEvent はログアウトトークンの events のキー（仕様の値）
const backchannelEvent = "http://schemas.openid.net/event/backchannel-logout"

// logoutTokenType はログアウトトークンの typ（仕様の値）
const logoutTokenType = "logout+jwt"

// HandleSessionsEnded は人のセッションが終わったときの処理（06-FR-15・40・41）。
// SessionID が nil なら、その人の全部のセッション（停止・休眠・全セッションの失効）。
// リフレッシュトークンとアクセストークンを失効させ、そのセッションで SSO したクライアントへログアウトトークンを送る。
// 送れなかったものがあれば、エラーを返す（outbox が後でやり直す。送り終えた分は MarkLoggedOut で記録する）。
// 送り直しで、先に送れたクライアントにも再び届くことがある（ログアウトは何度届いても同じ結果）。
func (s *Service) HandleSessionsEnded(ctx context.Context, ev SessionsEnded) error {
	now := s.now()
	var err error
	var rows []SessionClientRow
	if ev.SessionID == nil {
		if _, _, err = s.Store.RevokeForPerson(ctx, ev.PersonID, now); err != nil {
			return err
		}
		rows, err = s.Store.PendingSessionClientsForPerson(ctx, ev.PersonID)
	} else {
		if _, _, err = s.Store.RevokeForSession(ctx, *ev.SessionID, now); err != nil {
			return err
		}
		rows, err = s.Store.PendingSessionClientsForSession(ctx, *ev.SessionID)
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, r := range rows {
		if err := s.sendLogout(ctx, r, now); err != nil {
			errs = append(errs, fmt.Errorf("client %s: %w", r.ClientID, err))
		}
	}
	return errors.Join(errs...)
}

// sendLogout はひとつのクライアントへログアウトを送り、送り終えたことを記録する。
// backchannel_logout_uri がないクライアントは、送らずに記録だけする。
func (s *Service) sendLogout(ctx context.Context, r SessionClientRow, now time.Time) error {
	cl, err := s.Store.Client(ctx, r.ClientID)
	if err != nil {
		return err
	}
	if cl.BackchannelLogoutURI != "" {
		if !s.Ready() {
			return ErrUnavailable
		}
		sub, err := s.Subject(ctx, cl, r.PersonID)
		if err != nil {
			return err
		}
		tok, err := s.logoutToken(ctx, cl.ID, sub, r.SID, now)
		if err != nil {
			return err
		}
		if err := s.postLogout(ctx, cl.BackchannelLogoutURI, tok); err != nil {
			return err
		}
	}
	return s.Store.MarkLoggedOut(ctx, r.SessionID, r.ClientID, now)
}

// logoutToken はログアウトトークン（JWT。typ logout+jwt。ES256）を作る。nonce は入れない。
func (s *Service) logoutToken(ctx context.Context, aud, sub, sid string, now time.Time) (string, error) {
	claims := map[string]any{
		"iss":    s.Origin,
		"aud":    aud,
		"iat":    jwt.NewNumericDate(now),
		"exp":    jwt.NewNumericDate(now.Add(LogoutTokenTTL)),
		"jti":    newID().String(),
		"sub":    sub,
		"sid":    sid,
		"events": map[string]any{backchannelEvent: map[string]any{}},
	}
	return s.signJWT(ctx, logoutTokenType, claims)
}

// postLogout は logout_token を backchannel_logout_uri に POST する（form。仕様の形）。
// https だけを送る（開発用の localhost の http は除く）。リダイレクトは追わず、タイムアウトは短くする。
func (s *Service) postLogout(ctx context.Context, raw, token string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return errors.New("back-channel logout uri is not a valid URL")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && domain.IsLocalhost(u.Host)) {
		return errors.New("back-channel logout uri must be https")
	}
	ctx, cancel := context.WithTimeout(ctx, backchannelTimeout)
	defer cancel()
	form := url.Values{"logout_token": {token}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, raw, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cache-Control", "no-store")
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("back-channel logout: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("back-channel logout: status %d", resp.StatusCode)
	}
	return nil
}

// httpClient は送信の口（試験で差し替えられる）。既定は短いタイムアウトで、リダイレクトを追わない。
func (s *Service) httpClient() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return &http.Client{Timeout: backchannelTimeout, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
}
