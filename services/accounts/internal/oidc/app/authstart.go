package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/zitadel/oidc/v3/pkg/oidc"
)

// StartInput は、認可の画面（ブラウザの遷移）を通さずに認可要求を作る入口の中身（FedCM の id_assertion）。
// 登録・PKCE・スコープの検査は、ふつうの認可と同じ（CheckAuthorize）。
type StartInput struct {
	ClientID            string
	RedirectURI         string
	Scopes              []string
	Nonce               string
	CodeChallenge       string
	CodeChallengeMethod string
	// Pushed は、要求が PAR（request_uri）で来たか。PAR を要るクライアントは、真でなければ断る（06-FR-03）
	Pushed bool
}

// StartAuthorization は認可要求を確かめて保留の行にし、その id と、登録で絞ったスコープを返す（06-FR-01・02・04・20）。
// PAR を要るクライアントは、PAR で送った要求（Pushed）だけ受ける（06-FR-03）。FedCM の params は request_uri を入れる（07-FR-06）。
func (s *Service) StartAuthorization(ctx context.Context, in StartInput) (uuid.UUID, []string, error) {
	req := &oidc.AuthRequest{
		ClientID: in.ClientID, RedirectURI: in.RedirectURI, ResponseType: oidc.ResponseTypeCode,
		Scopes: in.Scopes, Nonce: in.Nonce, CodeChallenge: in.CodeChallenge,
		CodeChallengeMethod: oidc.CodeChallengeMethod(in.CodeChallengeMethod),
	}
	if err := s.CheckAuthorize(ctx, req); err != nil {
		return uuid.Nil, nil, err
	}
	if err := s.CheckPushed(ctx, in.ClientID, in.Pushed); err != nil {
		return uuid.Nil, nil, err
	}
	row, err := s.CreateAuthRequest(ctx, req)
	if err != nil {
		return uuid.Nil, nil, err
	}
	return row.ID, row.Params.Scopes, nil
}
