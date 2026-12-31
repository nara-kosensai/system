// Package app はモジュールを束ねて、サーバーを組み立てる（Wire。01-FR-03）。
package app

import (
	"context"
	"log/slog"

	accountsclient "github.com/fumikun/hr/services/system/internal/accounts/client"
	subapp "github.com/fumikun/hr/services/system/internal/documents/submission/app"
	notifypg "github.com/fumikun/hr/services/system/internal/notify/adapter/out/pg"
	notifyapp "github.com/fumikun/hr/services/system/internal/notify/app"
	privacyapp "github.com/fumikun/hr/services/system/internal/privacy/app"

	"github.com/google/wire"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/libs/go/platform/db"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/lifecycle"
	"github.com/fumikun/hr/libs/go/platform/outbox"
	"github.com/fumikun/hr/libs/go/platform/static"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/authz"
	authzpg "github.com/fumikun/hr/services/system/internal/authz/adapter/out/pg"
	dirapp "github.com/fumikun/hr/services/system/internal/directory/app"
	idpg "github.com/fumikun/hr/services/system/internal/identity/adapter/out/pg"
	idapp "github.com/fumikun/hr/services/system/internal/identity/app"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

// Version はビルドの版（-ldflags で埋め込む）。
type Version string

// PlatformSet は基盤の Provider（01-FR-03）。
var PlatformSet = wire.NewSet(
	ProvidePool,
	tx.NewRunner,
	wire.Bind(new(tx.Runner), new(*tx.PgxRunner)),
	wire.InterfaceValue(new(clock.Clock), clock.System{}),
	wire.InterfaceValue(new(idgen.Generator), idgen.V7{}),
	ProvideKeyring,
	wire.Bind(new(crypto.Envelope), new(*crypto.Keyring)),
	outbox.NewStore,
	wire.Bind(new(outbox.Publisher), new(*outbox.Store)),
	ProvideRelations,
	ProvideSubscribers,
	ProvideDispatcher,
	wire.Struct(new(lifecycle.Drain)),
)

// IdentitySet は ID 基盤（SPEC-03）の Provider。
var IdentitySet = wire.NewSet(
	idpg.NewStore,
	ProvideAuditRecorder,
	ProvideIdentityService,
	ProvidePhotoService,
	wire.Bind(new(port.StepUpChecker), new(*idapp.Service)),
	ProvideCookies,
	ProvideSessionMiddleware,
	ProvideOpRules,
	wire.Struct(new(IdentityHandler), "*"),
)

// ProgressSet は時間割の遅延（段6の一部）の Provider。
var ProgressSet = wire.NewSet(
	ProvideProgress,
	wire.Struct(new(ProgressHandler), "*"),
)

// SecuritySet は違反報告の受け口（SPEC-19）の Provider。
var SecuritySet = wire.NewSet(
	ProvideReports,
	wire.Struct(new(ReportsHandler), "*"),
)

// VotesSet は来場者アプリの取り込み（得票数・カタログ）の Provider。
var VotesSet = wire.NewSet(
	ProvideVotes,
	wire.Struct(new(VotesHandler), "*"),
)

// ShiftSet は希望（シフト）の Provider（SPEC-16 段5。旧 Hono の availability・scope）。
var ShiftSet = wire.NewSet(
	ProvideShift,
	ProvideShiftStructure,
	ProvideShiftAssign,
	ProvideAssignSolver,
	ProvideShiftUsers,
	wire.Struct(new(ShiftHandler), "*"),
)

// MapSet はマップの印・運営データ・変更の通知の Provider（16-FR-30〜32）。
var MapSet = wire.NewSet(
	ProvideMap,
	ProvideMapHub,
	wire.Struct(new(Affiliation), "*"),
	wire.Struct(new(MapHandler), "*"),
)

// OrgSet は組織図の Provider（旧 Hono の org。16-FR-50）。
var OrgSet = wire.NewSet(
	ProvideOrg,
	wire.Struct(new(OrgHandler), "*"),
)

// BuddycomSet は Buddycom 連携の Provider（16-FR-10〜13）。
var BuddycomSet = wire.NewSet(
	ProvideBuddycomLegacyKey,
	ProvideBuddycom,
	wire.Struct(new(BuddycomHandler), "*"),
)

// SiteSet はビルド済みの SPA の Provider。
var SiteSet = wire.NewSet(
	ProvideStatic,
)

// ProvideRelations は関係に基づく認可（SPEC-09）の判定を作る。同じ要求の中では一度だけ引く（09-FR-07）。
func ProvideRelations(r *tx.PgxRunner) authz.Resolver {
	return authz.CachedResolver{Next: authzpg.NewResolver(r)}
}

// ProvidePool は DB のプールを作る。戻り値の関数で閉じる。
func ProvidePool(ctx context.Context, cfg *config.Config) (*pgxpool.Pool, func(), error) {
	// DB_APP_ROLE があれば、その役割に切り替えて RLS を効かせる（空なら従来どおり）
	p, err := db.OpenRole(ctx, cfg.DatabaseURL, cfg.DBAppRole)
	if err != nil {
		return nil, nil, err
	}
	return p, p.Close, nil
}

// ProvideKeyring は用途ごとの主鍵を読む。鍵のない用途の機能は登録しない（01-FR-04）。
func ProvideKeyring(cfg *config.Config) (*crypto.Keyring, error) {
	return crypto.ParseKeyring(cfg.EncKeys)
}

// Subscribers はアウトボックスの購読者の一覧。モジュールが増えたらここに足す。
type Subscribers []outbox.Subscriber

func ProvideSubscribers(ob outbox.Publisher, notify *notifyapp.Service, dir *dirapp.Service, docs *subapp.Service, r *tx.PgxRunner, due subapp.DueCalc,
	acc *accountsclient.Client) Subscribers {
	subs := Subscribers{
		// POS（services/pos。別のプロセス）とのつなぎ
		posSuspendedRelay{ob: ob},
		posNoticeSubscriber{svc: notify},
		notifyapp.StoppedSubscriber{Svc: notify, Recipients: notifypg.NewStore(r)},
		notifyapp.ReadySubscriber{Svc: notify, Recipients: notifypg.NewStore(r)},
		notifyapp.ShiftPublishedSubscriber{Svc: notify, People: notifypg.NewStore(r)},
	}
	if acc != nil {
		// Kosensai ID の退会が失敗したときの再試行（privacy の退会が予約する）
		subs = append(subs, privacyapp.AccountWithdrawSubscriber{Accounts: accountWithdrawer{C: acc}})
	}
	subs = append(subs, newSubmissionSyncSubscribers(docs)...)
	return append(subs, newReviewTaskSubscribers(r, notify, due)...)
}

func ProvideDispatcher(r tx.Runner, c clock.Clock, log *slog.Logger, subs Subscribers) *outbox.Dispatcher {
	// pos. で始まるイベントは POS（services/pos）が配る。ここで取ると、購読者がないまま配信済みになって消える
	return outbox.NewDispatcher(r, c, log, subs...).WithTopicScope("", posTopicPrefix)
}

// VotesRoutes は旧 URL から、Go の API の URL への対応（server.go が書き換えて /api/v1 のハンドラに渡す）。
var VotesRoutes = map[string]string{
	"/api/admin/votes": "/api/v1/admin/votes",
	"/api/app/catalog": "/api/v1/catalog",
}

// ProvideBuddycomLegacyKey は旧い鍵（BUDDYCOM_ENC_KEY）。未設定なら nil。
func ProvideBuddycomLegacyKey(cfg *config.Config) BuddycomLegacyKey {
	return BuddycomLegacyKey(cfg.BuddycomLegacyKey)
}

// StaticSite はビルド済みの SPA。STATIC_DIR がなければ nil（SPA は配らない）。
type StaticSite struct{ *static.Site }

// ProvideStatic は STATIC_DIR の SPA を読む。index.html がなければ起動しない。
func ProvideStatic(cfg *config.Config) (StaticSite, error) {
	if cfg.StaticDir == "" {
		return StaticSite{}, nil
	}
	s, err := static.Load(static.Options{Dir: cfg.StaticDir, SiteURL: ownOrigin(cfg)})
	return StaticSite{s}, err
}
