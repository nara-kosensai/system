package app

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/wire"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/tx"
	accountsclient "github.com/fumikun/hr/services/system/internal/accounts/client"
	idpg "github.com/fumikun/hr/services/system/internal/identity/adapter/out/pg"
	idapp "github.com/fumikun/hr/services/system/internal/identity/app"
	notifydomain "github.com/fumikun/hr/services/system/internal/notify/domain"
)

// retainedSendHour は「まだ使う」人の一覧を accounts に送る時刻（日本時間の朝5時）。
// accounts は48時間より古い一覧では休眠を行わないので、毎日送れば、一日の抜けは問題にならない（03-FR-72）。
const retainedSendHour = 5

// RetainedSet は、KOS から Kosensai ID へ「まだ使う」人の一覧を送る部品（03-FR-72）。
var RetainedSet = wire.NewSet(ProvideRetainedJob)

// RetainedJob は、KOS の「まだ使う」一覧を accounts に送る（毎日。`hr accounts send-retained` と同じ）。
type RetainedJob struct {
	Svc  *idapp.Service
	Push idapp.RetainedPusher
}

// RunOnce は一覧を作って送る。送った中身を返す。
func (j *RetainedJob) RunOnce(ctx context.Context) (idapp.RetainedPush, error) {
	return j.Svc.PushRetained(ctx, j.Push)
}

// ProvideRetainedJob は一覧を送る仕事を組み立てる。ACCOUNTS_ISSUER がなければ nil（送らない。開発・試験）。
func ProvideRetainedJob(ident *idapp.Service, acc *accountsclient.Client) *RetainedJob {
	if acc == nil {
		return nil
	}
	return &RetainedJob{Svc: ident, Push: acc}
}

// retainedDailyWorker は毎朝5時（日本時間）に、一覧を送る（03-FR-72）。止まるのは ctx が終わったとき。
func retainedDailyWorker(job *RetainedJob, log *slog.Logger, c clock.Clock) func(context.Context) {
	return func(ctx context.Context) {
		for {
			now := c.Now().In(notifydomain.JST)
			next := time.Date(now.Year(), now.Month(), now.Day(), retainedSendHour, 0, 0, 0, notifydomain.JST)
			if !next.After(now) {
				next = next.AddDate(0, 0, 1)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(next.Sub(now)):
			}
			if _, err := job.RunOnce(ctx); err != nil && ctx.Err() == nil {
				log.WarnContext(ctx, "identity: 休眠の一覧を Kosensai ID へ送る", "err", err)
			}
		}
	}
}

// RunSendRetained は `hr accounts send-retained` の本体。次の年度の「まだ使う」人の一覧を、Kosensai ID へ送る。
// 何度動かしても安全（送るのは今の KOS の正。accounts は全体で置き換える）。送った年度と人数を返す。
func RunSendRetained(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, log *slog.Logger) (idapp.RetainedPush, error) {
	acc, err := ProvideAccountsClient(cfg)
	if err != nil {
		return idapp.RetainedPush{}, err
	}
	if acc == nil {
		return idapp.RetainedPush{}, errNoAccountsIssuer
	}
	r := tx.NewRunner(pool)
	svc := &idapp.Service{Store: idpg.NewStore(r), Runner: r, Clock: clock.System{}, Log: log}
	res, err := svc.PushRetained(ctx, acc)
	if err != nil {
		return res, err
	}
	log.InfoContext(ctx, "identity: Kosensai ID へ休眠の一覧を送った", "fiscal_year", res.Number, "persons", res.Count)
	return res, nil
}

var errNoAccountsIssuer = errors.New("ACCOUNTS_ISSUER が未設定のため、Kosensai ID と連携できません")
