package app

import (
	"context"

	"github.com/fumikun/hr/services/accounts/internal/api"
)

// MetaHandler は版と、設定が揃っていて使える機能を返す（01-FR-04）。
type MetaHandler struct {
	Version  string
	Features []string
}

func (h *MetaHandler) GetMeta(_ context.Context, _ api.GetMetaRequestObject) (api.GetMetaResponseObject, error) {
	f := h.Features
	if f == nil {
		f = []string{}
	}
	return api.GetMeta200JSONResponse{Version: h.Version, Features: f}, nil
}

// APIServer は OpenAPI の strict サーバー。各ハンドラの操作を合わせる。
type APIServer struct {
	*IdentityHandler
	*TOTPHandler
	*MetaHandler
	*OIDCHandler
	*SAMLHandler
	*BuddycomHandler
	*ProvisionHandler
}
