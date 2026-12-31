// Package db は PostgreSQL への接続とマイグレーション（goose）を扱う（01-FR-07, 01-FR-09）。
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/fumikun/hr/libs/go/platform/tx"
)

// Open はプールを作り、疎通を確かめる。役割は切り替えない（マイグレーションと検査が使う）。
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	return open(ctx, url, "")
}

// OpenRole は SET ROLE で役割（hr_app など）に切り替えるプールを作る。RLS を効かせるために使う（09-FR-20）。
// role が空なら Open と同じ。マイグレーションには使わない。
func OpenRole(ctx context.Context, url, role string) (*pgxpool.Pool, error) {
	return open(ctx, url, role)
}

func open(ctx context.Context, url, role string) (*pgxpool.Pool, error) {
	cfg, err := Config(url, role)
	if err != nil {
		return nil, err
	}
	p, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := p.Ping(ctx); err != nil {
		p.Close()
		return nil, fmt.Errorf("db: ping: %w", err)
	}
	return p, nil
}

// Config は接続の設定を作る。role が空でなければ、接続ごとに SET ROLE する。
func Config(url, role string) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("db: DATABASE_URL: %w", err)
	}
	WithHooks(cfg, role)
	return cfg, nil
}

// WithHooks は接続の設定に、行レベルセキュリティ用の設定（09-FR-21）と SET ROLE を付ける。
// 接続を借りるたびに、その ctx の主体で app.* を入れ直すので、前の利用者の値は残らない。
func WithHooks(cfg *pgxpool.Config, role string) {
	cfg.PrepareConn = func(ctx context.Context, conn *pgx.Conn) (bool, error) {
		// セッションの設定（false）。トランザクションの中では tx.Run の SET LOCAL 相当が上書きする
		_, err := conn.Exec(ctx, `SELECT set_config('app.person_id', $1, false),
		                              set_config('app.is_staff', $2, false),
		                              set_config('app.is_admin', $3, false),
		                              set_config('app.worker', $4, false)`,
			tx.PersonIDValue(ctx), tx.StaffValue(ctx), tx.AdminValue(ctx), tx.WorkerValue(ctx))
		// 設定できなかった接続は捨てる（主体のない接続で読めてしまうのを防ぐ）
		return err == nil, err
	}
	if role == "" {
		return
	}
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "SET ROLE "+pgx.Identifier{role}.Sanitize())
		if err != nil {
			return fmt.Errorf("db: SET ROLE %s: %w", role, err)
		}
		return nil
	}
}

func provider(p *pgxpool.Pool, fsys fs.FS) (*goose.Provider, *sql.DB, error) {
	sqldb := stdlib.OpenDBFromPool(p)
	gp, err := goose.NewProvider(goose.DialectPostgres, sqldb, fsys, goose.WithAllowOutofOrder(true))
	if err != nil {
		_ = sqldb.Close()
		return nil, nil, err
	}
	return gp, sqldb, nil
}

// fsys は goose の SQL マイグレーションの置き場所（KOS は services/system/db/migrations）。
// Up は未適用のマイグレーションをすべて適用する（hr migrate up）。
func Up(ctx context.Context, p *pgxpool.Pool, fsys fs.FS) ([]*goose.MigrationResult, error) {
	gp, sqldb, err := provider(p, fsys)
	if err != nil {
		return nil, err
	}
	defer sqldb.Close()
	return gp.Up(ctx)
}

// UpTo は version まで（version を含む）適用する。テストで、途中の版から動かすために使う。
func UpTo(ctx context.Context, p *pgxpool.Pool, fsys fs.FS, version int64) ([]*goose.MigrationResult, error) {
	gp, sqldb, err := provider(p, fsys)
	if err != nil {
		return nil, err
	}
	defer sqldb.Close()
	return gp.UpTo(ctx, version)
}

// DownTo は version より後の適用済みのマイグレーションを、逆順に戻す（version は残す）。テストの down に使う。
func DownTo(ctx context.Context, p *pgxpool.Pool, fsys fs.FS, version int64) ([]*goose.MigrationResult, error) {
	gp, sqldb, err := provider(p, fsys)
	if err != nil {
		return nil, err
	}
	defer sqldb.Close()
	return gp.DownTo(ctx, version)
}

// Status は各マイグレーションの適用状況を返す。
func Status(ctx context.Context, p *pgxpool.Pool, fsys fs.FS) ([]*goose.MigrationStatus, error) {
	gp, sqldb, err := provider(p, fsys)
	if err != nil {
		return nil, err
	}
	defer sqldb.Close()
	return gp.Status(ctx)
}

// Pending は未適用のマイグレーションがあるかを返す（/readyz で使う）。
func Pending(ctx context.Context, p *pgxpool.Pool, fsys fs.FS) (bool, error) {
	gp, sqldb, err := provider(p, fsys)
	if err != nil {
		return false, err
	}
	defer sqldb.Close()
	return gp.HasPending(ctx)
}

// ErrNotLegacy は baseline の対象（Drizzle で作った既存の DB）ではない。
var ErrNotLegacy = errors.New("db: cannot baseline because the Drizzle tables (users, __drizzle_migrations) were not found")

// ErrDrizzleBehind は既存の DB が Drizzle の最終マイグレーション（0017）まで進んでいない。
var ErrDrizzleBehind = errors.New("db: Drizzle migrations are not applied up to 0017; this database predates the Go server; migrate it with a release that still contains server/ (05c248d or earlier) first")

// drizzleMigrationCount は移行前の Drizzle の SQL ファイルの数（0000〜0017）。baseline はこの状態に相当する。
const drizzleMigrationCount = 18

// Baseline は Drizzle で作った既存の DB に、baseline（00001）を適用済みとして記録する（SPEC-02 §5-1）。
// 新しい DB には使わない（up でよい）。何度呼んでもよい。
func Baseline(ctx context.Context, p *pgxpool.Pool, fsys fs.FS) error {
	var hasUsers, hasDrizzle bool
	if err := p.QueryRow(ctx, `SELECT to_regclass('public.users') IS NOT NULL, to_regclass('drizzle.__drizzle_migrations') IS NOT NULL`).Scan(&hasUsers, &hasDrizzle); err != nil {
		return err
	}
	if !hasUsers || !hasDrizzle {
		return ErrNotLegacy
	}
	var n int
	if err := p.QueryRow(ctx, `SELECT count(*) FROM drizzle.__drizzle_migrations`).Scan(&n); err != nil {
		return err
	}
	if n < drizzleMigrationCount {
		return ErrDrizzleBehind
	}
	gp, sqldb, err := provider(p, fsys)
	if err != nil {
		return err
	}
	defer sqldb.Close()
	// 版表を作る（goose が無ければ作る）
	if _, err := gp.GetDBVersion(ctx); err != nil {
		return err
	}
	_, err = p.Exec(ctx, `INSERT INTO goose_db_version (version_id, is_applied)
	                      SELECT 1, true WHERE NOT EXISTS (SELECT 1 FROM goose_db_version WHERE version_id = 1)`)
	return err
}

// UpWithBaseline は、Drizzle で作った既存の DB なら先に baseline を記録してから、未適用を全部適用する。
// 新しい DB（Drizzle の表がない）では baseline をしないで、そのまま up する。
// 既存の DB が Drizzle の最後まで進んでいなければ、ErrDrizzleBehind を返す（何も適用しない）。
func UpWithBaseline(ctx context.Context, p *pgxpool.Pool, fsys fs.FS) ([]*goose.MigrationResult, error) {
	if err := Baseline(ctx, p, fsys); err != nil && !errors.Is(err, ErrNotLegacy) {
		return nil, err
	}
	return Up(ctx, p, fsys)
}
