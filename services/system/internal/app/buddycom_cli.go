package app

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/tx"
	bcapp "github.com/fumikun/hr/services/system/internal/buddycom/app"
)

// RunBuddycomReencrypt は `hr buddycom reencrypt` の本体。旧い形の Buddycom のパスワードを、新しい形に書き直す（16-FR-11）。
// サーバーの起動では動かさず、呼ばれたときだけ動く。何度動かしても安全。
func RunBuddycomReencrypt(ctx context.Context, pool *pgxpool.Pool, kr *crypto.Keyring, legacy BuddycomLegacyKey, log *slog.Logger) (bcapp.ReencryptResult, error) {
	c := clock.System{}
	r := tx.NewRunner(pool)
	svc := ProvideBuddycom(r, ProvideAuditRecorder(r, c, idgen.V7{}), kr, legacy, c)
	res, err := svc.Reencrypt(ctx, bcapp.Actor{})
	log.InfoContext(ctx, "buddycom: パスワードの再暗号化", "rewritten", res.Rewritten, "skipped", res.Skipped, "failed", res.Failed)
	return res, err
}
