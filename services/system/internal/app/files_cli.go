package app

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/files/adapter/out/pg"
	filesapp "github.com/fumikun/hr/services/system/internal/files/app"
)

// RunFilesMigrateToR2 は `hr files migrate-to-r2` の本体。DB に置いた添付の中身を R2 にコピーして、保存先を切り替える。
// R2_* が設定されていなければ動かない。何度動かしても安全（切り替えた行は次から対象外。SPEC-11 11-FR-50、SPEC-19 19-NFR-21）。
func RunFilesMigrateToR2(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, log *slog.Logger) (filesapp.MigrationResult, error) {
	if !cfg.R2Enabled() {
		return filesapp.MigrationResult{}, errors.New("R2_ENDPOINT・R2_BUCKET・R2_ACCESS_KEY_ID・R2_SECRET_ACCESS_KEY を設定してから実行してください")
	}
	objects := ProvideObjectStore(cfg)
	st := pg.NewStore(tx.NewRunner(pool))
	svc := &filesapp.Service{Store: st, Blobs: st, Objects: objects, Presigner: objects, Scanner: filesapp.PassScanner{}, Now: time.Now}
	// 人の要求ではないので、RLS を迂回するシステムの印を付ける（09-FR-23）
	res, err := svc.MigrateToR2(tx.WithSystem(ctx))
	log.InfoContext(ctx, "files: migrate-to-r2", "migrated", res.Migrated, "skipped", res.Skipped, "failed", len(res.Failures))
	return res, err
}
