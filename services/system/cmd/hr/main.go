// hr は高専祭 統合運営プラットフォームのサーバー。
//
//	hr serve              HTTP サーバーとワーカー
//	hr migrate up         未適用のマイグレーションを適用する
//	hr migrate status     適用状況を表示する
//	hr migrate baseline   移行前（Drizzle）に作った DB を goose に引き継ぐ（SPEC-02 §5-1）
//	hr vapid-key          Web Push の VAPID の秘密鍵を新しく作って表示する（WEBPUSH_VAPID_PRIVATE_KEY）
//	hr dev-keys <dir>     開発用の RP の鍵（秘密鍵の PEM と Kosensai ID に登録する JWK Set）を dir に作る（既にあれば作らない）
//	hr files migrate-to-r2  DB に置いた添付の中身を R2 にコピーし、保存先を切り替える（何度動かしても安全。SPEC-11 11-FR-50）
//	hr buddycom reencrypt Buddycom の旧い形のパスワードを、新しい形に書き直す（呼ばれたときだけ動く。16-FR-11）
//	hr accounts send-retained  次の年度も「まだ使う」人の一覧を、Kosensai ID（accounts）へ送る（何度動かしても安全。03-FR-72）
//	hr accounts import-microsoft [--dry-run] [--accounts-database-url=<DSN>]  Kosensai ID の Microsoft の結び付きを、Entra 直結の person_microsoft に取り込む（accounts は読むだけ。何度動かしても安全。ENTRA_PLAN.md A6）
//	hr dev-seed --accounts テストアカウントと部門だけを作る（使える場所は dev-seed と同じ）
//	hr dev-seed [--reset]  開発用のテストデータ（人・団体・様式・提出の状態）を作る。開発用ログインが有効な localhost とステージングだけ（何度動かしても安全）
//	hr version            版を表示する
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/libs/go/platform/db"
	"github.com/fumikun/hr/libs/go/platform/logging"
	"github.com/fumikun/hr/libs/go/platform/logsafe"
	"github.com/fumikun/hr/libs/go/platform/webpush"
	"github.com/fumikun/hr/libs/go/rp/auth/devkeys"
	"github.com/fumikun/hr/services/system/db/migrations"
	"github.com/fumikun/hr/services/system/internal/app"
)

// version はビルド時に -ldflags "-X main.version=..." で埋め込む。
var version = "dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return usage()
	}
	if args[0] == "version" {
		fmt.Println(version)
		return nil
	}
	if args[0] == "vapid-key" {
		k, err := webpush.GenerateKey()
		if err != nil {
			return err
		}
		fmt.Println(k)
		return nil
	}
	if args[0] == "dev-keys" {
		// 開発用の RP の鍵（KOS の秘密鍵と、Kosensai ID に登録する JWK Set）を dir に作る。既にあるものは作らない
		if len(args) != 2 {
			return usage()
		}
		written, err := devkeys.Ensure(args[1])
		if err != nil {
			return err
		}
		if len(written) == 0 {
			fmt.Println("dev keys: already present")
		} else {
			fmt.Printf("dev keys: wrote %v\n", written)
		}
		return nil
	}
	level, err := logging.ParseLevel(os.Getenv("LOG_LEVEL"))
	if err != nil {
		return err
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level, ReplaceAttr: logsafe.ReplaceAttr})) // 秘密情報は伏せ、値は安全にする（19-FR-22）
	slog.SetDefault(log)
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	switch args[0] {
	case "serve":
		if cfg.AuthURL == "" {
			return fmt.Errorf("set AUTH_URL (the public URL of KOS, used for the login redirects and cookies)")
		}
		for _, w := range cfg.Warnings {
			log.Warn(w)
		}
		// 未適用のマイグレーションがあれば、起動しない（テーブルがないまま裏の仕事が失敗し続けるのを防ぐ）
		if err := checkNoPendingMigrations(ctx, cfg.DatabaseURL); err != nil {
			return err
		}
		srv, cleanup, err := app.InitializeServer(ctx, cfg, log, app.Version(version))
		if err != nil {
			return err
		}
		defer cleanup()
		return srv.Run(ctx)
	case "files":
		if len(args) >= 2 && args[1] == "migrate-to-r2" {
			pool, err := db.Open(ctx, cfg.DatabaseURL)
			if err != nil {
				return err
			}
			defer pool.Close()
			res, err := app.RunFilesMigrateToR2(ctx, cfg, pool, log)
			fmt.Printf("migrated=%d skipped=%d failed=%d\n", res.Migrated, res.Skipped, len(res.Failures))
			for _, f := range res.Failures {
				fmt.Printf("failed %s: %s\n", f.ID, f.Reason)
			}
			if err != nil {
				return err
			}
			if len(res.Failures) > 0 {
				return fmt.Errorf("%d 件を移せませんでした。直してからもう一度動かしてください（移せた分は残ります）", len(res.Failures))
			}
			return nil
		}
		return usage()
	case "accounts":
		if len(args) >= 2 && args[1] == "import-microsoft" {
			return runImportMicrosoft(ctx, cfg, log, args[2:])
		}
		if len(args) >= 2 && args[1] == "send-retained" {
			pool, err := db.Open(ctx, cfg.DatabaseURL)
			if err != nil {
				return err
			}
			defer pool.Close()
			res, err := app.RunSendRetained(ctx, cfg, pool, log)
			if err != nil {
				return err
			}
			fmt.Printf("fiscal_year=%d persons=%d\n", res.Number, res.Count)
			return nil
		}
		return usage()
	case "dev-seed":
		if len(args) == 2 && args[1] == "--accounts" {
			return app.RunDevSeedAccounts(ctx, cfg)
		}
		reset := false
		for _, a := range args[1:] {
			if a != "--reset" {
				return usage()
			}
			reset = true
		}
		res, err := app.RunDevSeed(ctx, cfg, log, app.Version(version), reset)
		if err != nil {
			return err
		}
		printDevSeed(res)
		return nil
	case "buddycom":
		if len(args) < 2 || args[1] != "reencrypt" {
			return usage()
		}
		kr, err := app.ProvideKeyring(cfg)
		if err != nil {
			return err
		}
		if !kr.Has(crypto.PurposeBuddycom) {
			return fmt.Errorf("set ENC_KEYS_BUDDYCOM (kid:base64) before reencrypt")
		}
		pool, err := db.Open(ctx, cfg.DatabaseURL)
		if err != nil {
			return err
		}
		defer pool.Close()
		res, err := app.RunBuddycomReencrypt(ctx, pool, kr, cfg.BuddycomLegacyKey, log)
		if err != nil {
			return err
		}
		fmt.Printf("rewritten=%d skipped=%d failed=%d\n", res.Rewritten, res.Skipped, res.Failed)
		if res.Failed > 0 {
			return fmt.Errorf("%d 件を書き直せませんでした（BUDDYCOM_ENC_KEY と ENC_KEYS_BUDDYCOM を確かめてください）", res.Failed)
		}
		return nil
	case "migrate":
		if len(args) < 2 {
			return usage()
		}
		pool, err := db.Open(ctx, cfg.DatabaseURL)
		if err != nil {
			return err
		}
		defer pool.Close()
		switch args[1] {
		case "up":
			res, err := db.UpWithBaseline(ctx, pool, migrations.FS)
			for _, r := range res {
				log.Info("migrated", "version", r.Source.Version, "path", r.Source.Path, "ms", r.Duration.Milliseconds())
			}
			return err
		case "status":
			st, err := db.Status(ctx, pool, migrations.FS)
			if err != nil {
				return err
			}
			for _, s := range st {
				fmt.Printf("%-8s %05d %s\n", s.State, s.Source.Version, s.Source.Path)
			}
			return nil
		case "baseline":
			if err := db.Baseline(ctx, pool, migrations.FS); err != nil {
				return err
			}
			log.Info("baseline を記録しました")
			return nil
		}
	}
	return usage()
}

func usage() error {
	return fmt.Errorf("usage: hr serve | hr migrate up|status|baseline | hr files migrate-to-r2 | hr buddycom reencrypt | hr accounts send-retained | hr accounts import-microsoft [--dry-run] [--accounts-database-url=<DSN>] | hr dev-seed [--accounts | --reset] | hr vapid-key | hr dev-keys <dir> | hr version")
}

// checkNoPendingMigrations は、未適用のマイグレーションがあればエラーを返す。
func checkNoPendingMigrations(ctx context.Context, databaseURL string) error {
	pool, err := db.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	pending, err := db.Pending(ctx, pool, migrations.FS)
	if err != nil {
		return err
	}
	if pending {
		return fmt.Errorf("database has pending migrations; run: go run ./cmd/hr migrate up (or pnpm db:migrate)")
	}
	return nil
}

// printDevSeed は dev-seed の結果を表で出す（人の役割・様式の画面・提出の状態と画面の URL）。
func printDevSeed(res *app.DevSeedResult) {
	fmt.Println("\n== 開発用の人（ログイン画面のテストアカウント。役割は画面の表示のとおり）")
	for _, p := range res.People {
		fmt.Printf("  %-28s %-16s %s\n", p.Email, p.Name, p.Role)
	}
	fmt.Println("\n== 様式・要件（管理者の画面）")
	for _, f := range res.Forms {
		fmt.Printf("  %s  %s%s\n", f.Name, res.BaseURL, f.URL)
	}
	fmt.Println("\n== 提出の状態（団体の画面。審査の画面が付くものは併記）")
	for _, p := range res.Pages {
		fmt.Printf("  %s | %s | %s | %s | %s%s", p.Form, p.Org, p.Who, p.Status, res.BaseURL, p.URL)
		if p.ReviewURL != "" {
			fmt.Printf(" | 審査 %s%s", res.BaseURL, p.ReviewURL)
		}
		fmt.Println()
	}
}

// runImportMicrosoft は `hr accounts import-microsoft` の本体。accounts の DSN は --accounts-database-url か、環境変数 ACCOUNTS_DATABASE_URL。
// 結果は件数だけを表示する（メールや名前は出さない）。
func runImportMicrosoft(ctx context.Context, cfg *config.Config, log *slog.Logger, args []string) error {
	dryRun := false
	dsn := os.Getenv("ACCOUNTS_DATABASE_URL")
	for _, a := range args {
		switch {
		case a == "--dry-run":
			dryRun = true
		case len(a) > len("--accounts-database-url=") && a[:len("--accounts-database-url=")] == "--accounts-database-url=":
			dsn = a[len("--accounts-database-url="):]
		default:
			return usage()
		}
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	res, err := app.RunImportMicrosoft(ctx, cfg, pool, dsn, dryRun, log)
	if err != nil {
		return err
	}
	mode := "取り込みました"
	if res.DryRun {
		mode = "dry-run（書いていません。取り込んだ場合の件数）"
	}
	fmt.Printf("import-microsoft: %s\n", mode)
	fmt.Printf("candidates=%d inserted=%d existing=%d\n", res.Candidates, res.Inserted, res.Existing)
	fmt.Printf("skipped: invalid=%d tenant_not_allowed=%d withdrawn=%d no_kos_person=%d\n",
		res.SkippedInvalid, res.SkippedTenant, res.SkippedWithdrawn, res.SkippedNoPerson)
	fmt.Printf("active_without_microsoft_link=%d status_mismatch=%d\n", res.ActiveUnlinked, res.StatusMismatch)
	for _, v := range res.StatusMismatches {
		fmt.Println("status_mismatch:", v)
	}
	return nil
}
