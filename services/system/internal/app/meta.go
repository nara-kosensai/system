package app

import (
	"context"
	"sort"

	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/services/system/internal/api"
	idapp "github.com/fumikun/hr/services/system/internal/identity/app"
)

// MetaHandler は GET /api/v1/meta。
type MetaHandler struct {
	Version  Version
	Keys     *crypto.Keyring
	Cfg      *config.Config
	Identity *idapp.Service
}

func (h *MetaHandler) GetMeta(_ context.Context, _ api.GetMetaRequestObject) (api.GetMetaResponseObject, error) {
	// 設定が揃っている機能だけを出す（01-FR-04）。機能が増えたらここに足す。
	features := []string{}
	for _, p := range []crypto.Purpose{crypto.PurposeBuddycom, crypto.PurposeSensitive, crypto.PurposeFiles} {
		if h.Keys.Has(p) {
			features = append(features, "crypto:"+string(p))
		}
	}
	// ログイン画面はこれを見て、開発用ログインを出す。auth:go は、開いたままの古い版の画面のために残す
	features = append(features, "auth:go")
	// Microsoft Entra ID に直接つないでいる（画面は FedCM を使わず、学校の Microsoft のボタンだけを出す）
	if h.Cfg.EntraEnabled() {
		features = append(features, "auth:entra")
	}
	if h.Identity.DevLogin {
		features = append(features, "auth:dev-login")
	}
	sort.Strings(features)
	// POS の口（模擬店のレジ）の origin。KOS の画面はここへのリンクを出す（POS が動いているときだけ）
	var posOrigin *string
	if h.Cfg.POSEnabled() {
		o := h.Cfg.POSPublicOrigin
		posOrigin = &o
	}
	return api.GetMeta200JSONResponse{Version: string(h.Version), Features: features, PosOrigin: posOrigin}, nil
}

// APIServer は生成した StrictServerInterface を、モジュールのハンドラを埋め込んで満たす。
// モジュールを足したら、そのハンドラをここに埋め込む。
type APIServer struct {
	*MetaHandler
	*IdentityHandler
	*VotesHandler
	*ReportsHandler
	*ProgressHandler
	*DirectoryHandler
	*DocumentsHandler
	*NotifyHandler
	*FilesHandler
	*MaterialsHandler
	*AccountingHandler
	*SubmissionHandler
	*PrivacyHandler
	*AuditHandler
	*ShiftHandler
	*OrgHandler
	*MapHandler
	*BuddycomHandler
	*InviteHandler
	*MCPHandler
	*StagingAccessHandler
}

var _ api.StrictServerInterface = (*APIServer)(nil)
