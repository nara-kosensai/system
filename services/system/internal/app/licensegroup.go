package app

import (
	"github.com/google/wire"

	"github.com/fumikun/hr/libs/go/platform/tx"
	lgpg "github.com/fumikun/hr/services/system/internal/licensegroup/adapter/out/pg"
	lgapp "github.com/fumikun/hr/services/system/internal/licensegroup/app"
)

// LicenseSet は執行部・放送部の所属の Provider（ユーザーの所属と、招待の登録での追加）。
var LicenseSet = wire.NewSet(
	ProvideLicenseService,
)

// ProvideLicenseService は執行部・放送部の所属のユースケース。
func ProvideLicenseService(r *tx.PgxRunner) *lgapp.Service {
	return &lgapp.Service{Store: lgpg.NewStore(r)}
}
