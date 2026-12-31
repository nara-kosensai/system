package app

import (
	"log/slog"

	"github.com/google/wire"

	auditpg "github.com/fumikun/hr/libs/go/audit/adapter/out/pg"
	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/tx"
	docpg "github.com/fumikun/hr/services/system/internal/documents/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/files/adapter/out/r2"
	notifypg "github.com/fumikun/hr/services/system/internal/notify/adapter/out/pg"
	notifyapp "github.com/fumikun/hr/services/system/internal/notify/app"
	"github.com/fumikun/hr/services/system/internal/retention"
)

// RetentionSet は個人情報の自動消去（SPEC-19 19-FR-61・62）の組み立て。
var RetentionSet = wire.NewSet(ProvideRetention)

// ProvideRetention は毎日の消去ジョブを組み立てる。消去口は各モジュールの adapter を登録する。
// 動くかどうかは RETENTION_ENABLED で決まる（ProvideServer 側で見る）。消すかどうかは RETENTION_DRY_RUN で決まる。
func ProvideRetention(cfg *config.Config, r *tx.PgxRunner, rec auditport.Recorder, c clock.Clock, log *slog.Logger, inbox *notifyapp.Service, objects *r2.Store) *retention.Job {
	// R2 を設定していないときは nil（R2 の中身がなければ、消す相手もいない）
	var del docpg.ObjectDeleter
	if objects != nil {
		del = objects
	}
	return &retention.Job{
		Notifiers: []retention.Notifier{&notifyapp.RetentionNotices{Store: notifypg.NewRetentionNoticeStore(r), Inbox: inbox, Now: c.Now}},
		Purgers:   []retention.Purger{docpg.NewFilePurger(r, del), docpg.NewDataPurger(r), auditpg.NewPurger(r)},
		Audit:     rec,
		Log:       log,
		Now:       c.Now,
		DryRun:    cfg.RetentionDryRun,
	}
}
