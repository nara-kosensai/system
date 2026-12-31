package app

import (
	"context"
	"encoding/base64"
	"net/url"
	"strings"
	"time"

	"github.com/zitadel/oidc/v3/pkg/oidc"
)

// errInvalidRequestURI は request_uri の誤り（RFC 9126 §2.3）。
func errInvalidRequestURI() *oidc.Error {
	return &oidc.Error{ErrorType: "invalid_request_uri", Description: "request_uri is invalid"}
}

// requestURIPrefix は PAR の request_uri の接頭辞（RFC 9126 §2.2）。
const requestURIPrefix = "urn:ietf:params:oauth:request_uri:"

// PushRequest は PAR の要求の中身（form の形）を保存し、request_uri を返す（06-FR-03）。
// 中身は呼び出し側が確かめてから渡す。request_uri はハッシュで保存する。
func (s *Service) PushRequest(ctx context.Context, clientID, params string) (string, int64, error) {
	raw, err := randomBytes(32)
	if err != nil {
		return "", 0, err
	}
	now := s.now()
	if err := s.Store.InsertPushed(ctx, codeHash(raw), clientID, params, now, now.Add(PARTTL)); err != nil {
		return "", 0, err
	}
	return requestURIPrefix + b64(raw), int64(PARTTL / time.Second), nil
}

// UsePushed は request_uri を一度だけ使い、押し付けられた要求の form を返す（60秒・1回限り。06-FR-03）。
// client_id が付いていれば、押し付けたクライアントと一致しなければならない。
func (s *Service) UsePushed(ctx context.Context, requestURI, clientID string) (url.Values, error) {
	if !strings.HasPrefix(requestURI, requestURIPrefix) {
		return nil, errInvalidRequestURI()
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(requestURI, requestURIPrefix))
	if err != nil {
		return nil, errInvalidRequestURI()
	}
	row, err := s.Store.TakePushed(ctx, codeHash(raw), s.now())
	if IsNotFound(err) {
		return nil, &oidc.Error{ErrorType: "invalid_request_uri", Description: "request_uri is unknown, expired or already used"}
	}
	if err != nil {
		return nil, err
	}
	if clientID != "" && clientID != row.ClientID {
		return nil, oidc.ErrInvalidRequest().WithDescription("client_id does not match the pushed request")
	}
	q, err := url.ParseQuery(row.Params)
	if err != nil {
		return nil, err
	}
	q.Set("client_id", row.ClientID)
	return q, nil
}

// CheckPushed は、PAR を必須にしたクライアントが PAR で来ているかを確かめる（06-FR-03）。
func (s *Service) CheckPushed(ctx context.Context, clientID string, pushed bool) error {
	cl, err := s.Store.Client(ctx, clientID)
	if err != nil {
		return oidc.ErrInvalidRequest().WithDescription("unknown client")
	}
	if cl.RequirePAR && !pushed {
		return oidc.ErrInvalidRequest().WithDescription("pushed authorization request is required for this client")
	}
	return nil
}
