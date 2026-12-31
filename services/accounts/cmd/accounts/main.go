// Command accounts は Kosensai ID（ログインの基盤）のサーバーと、運用の道具。
//
//	accounts serve                 … HTTP サーバー（既定 :3002。ADDR・PORT）
//	accounts migrate up|status     … DB のマイグレーション（ACCOUNTS_DATABASE_URL）
//	accounts admin grant <email>   … 最初の管理者を作る（または既存の人を管理者にする）
//	accounts import-legacy --system-database-url=… [--dry-run] [--legacy-webauthn-rp-id=…]
//	                               … 旧 KOS（system の DB）から人・Microsoft・パスキーを移す（SPEC-02 の移行の日）
//	accounts version
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/fumikun/hr/libs/go/platform/db"
	"github.com/fumikun/hr/libs/go/platform/logging"
	"github.com/fumikun/hr/services/accounts/db/migrations"
	"github.com/fumikun/hr/services/accounts/internal/app"
	"github.com/fumikun/hr/services/accounts/internal/config"
	"github.com/fumikun/hr/services/accounts/internal/legacyimport"
	oidcdomain "github.com/fumikun/hr/services/accounts/internal/oidc/domain"
)

// version はビルド時に -ldflags "-X main.version=…" で入れる
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		return usage()
	}
	if args[0] == "version" {
		fmt.Println(version)
		return 0
	}
	level, err := logging.ParseLevel(os.Getenv("LOG_LEVEL"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	log := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	switch args[0] {
	case "serve":
		return serve(log)
	case "migrate":
		if len(args) != 2 || (args[1] != "up" && args[1] != "status") {
			return usage()
		}
		return migrate(log, args[1])
	case "admin":
		if len(args) != 3 || args[1] != "grant" {
			return usage()
		}
		return grant(log, args[2])
	case "oidc":
		if len(args) < 3 || args[1] != "client" {
			return usage()
		}
		switch args[2] {
		case "add":
			return oidcClientAdd(log, args[3:])
		case "update":
			return oidcClientUpdate(log, args[3:])
		}
		return usage()
	case "import-legacy":
		return importLegacy(log, args[1:])
	}
	return usage()
}

func usage() int {
	fmt.Fprintln(os.Stderr, "usage: accounts serve | migrate up|status | admin grant <email> | import-legacy --system-database-url=URL [--dry-run] [--legacy-webauthn-rp-id=ID] | oidc client add --id ID --name NAME --redirect URL ... [--post-logout URL] [--backchannel URL] --jwks FILE --scope S ... [--first-party] [--service] [--access-ttl 10m] [--if-missing] | oidc client update --id ID --fedcm-origin URL ... | version")
	return 2
}

func load() (*config.Config, error) {
	return config.Load(os.Getenv)
}

func serve(log *slog.Logger) int {
	cfg, err := load()
	if err != nil {
		log.Error("config", "err", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv, cleanup, err := app.Build(ctx, cfg, log, version)
	if err != nil {
		log.Error("build", "err", err)
		return 1
	}
	defer cleanup()
	if err := srv.Run(ctx); err != nil {
		log.Error("serve", "err", err)
		return 1
	}
	return 0
}

func migrate(log *slog.Logger, cmd string) int {
	cfg, err := load()
	if err != nil {
		log.Error("config", "err", err)
		return 1
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("db", "err", err)
		return 1
	}
	defer pool.Close()
	if cmd == "up" {
		res, err := db.Up(ctx, pool, migrations.FS)
		if err != nil {
			log.Error("migrate up", "err", err)
			return 1
		}
		fmt.Printf("applied %d migration(s)\n", len(res))
		return 0
	}
	st, err := db.Status(ctx, pool, migrations.FS)
	if err != nil {
		log.Error("migrate status", "err", err)
		return 1
	}
	for _, s := range st {
		fmt.Printf("%s\t%v\n", s.Source.Path, s.State)
	}
	return 0
}

// grant は人を管理者にする（CLI。操作の記録には主体がない）。
// 人がいなければ、メールと表示名（既定はメールの@より前）で有効な人を作る。
func grant(log *slog.Logger, email string) int {
	cfg, err := load()
	if err != nil {
		log.Error("config", "err", err)
		return 1
	}
	ctx := context.Background()
	if err := app.GrantAdmin(ctx, cfg, log, email); err != nil {
		log.Error("admin grant", "err", err)
		return 1
	}
	fmt.Println("granted admin to", email)
	return 0
}

// oidcClientAdd は OIDC のクライアントを作る（運用者の CLI。KOS の login と内部 API の service の最初の登録に使う）。
// 機密（private_key_jwt）だけ作る。公開の鍵（JWK Set）はファイルから読む（秘密鍵は渡さない）。
// importLegacy は旧 KOS（system の DB）から Kosensai ID へ移す（internal/legacyimport）。
func importLegacy(log *slog.Logger, args []string) int {
	fs := flag.NewFlagSet("import-legacy", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	systemURL := fs.String("system-database-url", "", "旧 KOS（system）の DB の接続文字列。読むだけ（必須）")
	dryRun := fs.Bool("dry-run", false, "同じ処理をして最後に巻き戻す（何も残さない）")
	legacyRP := fs.String("legacy-webauthn-rp-id", "", "system がパスキーを登録したときの RP ID。空ならパスキーは移さない")
	if err := fs.Parse(args); err != nil || *systemURL == "" || fs.NArg() != 0 {
		return usage()
	}
	cfg, err := load()
	if err != nil {
		log.Error("config", "err", err)
		return 1
	}
	if cfg.DatabaseURL == "" {
		log.Error("config", "err", "ACCOUNTS_DATABASE_URL is not set")
		return 1
	}
	ctx := context.Background()
	sysPool, err := db.Open(ctx, *systemURL)
	if err != nil {
		log.Error("system db", "err", err)
		return 1
	}
	defer sysPool.Close()
	accPool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("accounts db", "err", err)
		return 1
	}
	defer accPool.Close()
	sum, err := legacyimport.Run(ctx, sysPool, accPool, legacyimport.Options{
		DryRun: *dryRun, LegacyRPID: *legacyRP, RPID: cfg.WebAuthnRPID,
	}, log)
	if err != nil {
		log.Error("import-legacy", "err", err)
		return 1
	}
	sum.Print(os.Stdout)
	return 0
}

func oidcClientAdd(log *slog.Logger, args []string) int {
	fs := flag.NewFlagSet("oidc client add", flag.ContinueOnError)
	var redirects, scopes multi
	id := fs.String("id", "", "client id")
	name := fs.String("name", "", "表示名")
	post := fs.String("post-logout", "", "post_logout_redirect_uri（1つ。複数は後で足す）")
	backchannel := fs.String("backchannel", "", "backchannel_logout_uri")
	jwks := fs.String("jwks", "", "公開の鍵の JWK Set のファイル")
	firstParty := fs.Bool("first-party", false, "公式アプリ（同意の画面に公式の印を出す・sub は人の UUID）")
	service := fs.Bool("service", false, "サービスどうしの呼び出し（client_credentials）のクライアント")
	accessTTL := fs.Duration("access-ttl", oidcdomain.MaxAccessTokenTTL, "アクセストークンの有効期間（1分〜10分。既定は10分）")
	ifMissing := fs.Bool("if-missing", false, "同じ ID のクライアントが既にあれば、何もしない（開発の準備を何度しても安全に）")
	fs.Var(&redirects, "redirect", "redirect_uri（繰り返せる）")
	fs.Var(&scopes, "scope", "許すスコープ（繰り返せる）")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	raw, err := os.ReadFile(*jwks)
	if err != nil || *jwks == "" {
		log.Error("oidc client add: --jwks の読み込み", "err", err)
		return 2
	}
	in := oidcdomain.ClientInput{
		ID: *id, Name: *name, Kind: oidcdomain.KindConfidential, AuthMethod: oidcdomain.AuthMethodJWT,
		FirstParty: *firstParty, RedirectURIs: redirects, BackchannelLogoutURI: *backchannel,
		AllowedScopes: scopes, JWKS: json.RawMessage(raw), Service: *service, AccessTokenTTL: *accessTTL,
	}
	if *post != "" {
		in.PostLogoutRedirectURIs = []string{*post}
	}
	cfg, err := load()
	if err != nil {
		log.Error("config", "err", err)
		return 1
	}
	created, err := app.OIDCClientAdd(context.Background(), cfg, log, in, *ifMissing)
	if err != nil {
		log.Error("oidc client add", "err", err)
		return 1
	}
	if !created {
		fmt.Println("oidc client already exists, skipped", *id)
		return 0
	}
	fmt.Println("added oidc client", *id)
	return 0
}

// oidcClientUpdate は、クライアントの FedCM の許可オリジンを置き換える（--fedcm-origin を繰り返す。二者承認を通さない運用の修正）。
// 指定した一覧が、そのまま新しい一覧になる（足すのではない）。
func oidcClientUpdate(log *slog.Logger, args []string) int {
	fs := flag.NewFlagSet("oidc client update", flag.ContinueOnError)
	id := fs.String("id", "", "client id")
	var origins multi
	fs.Var(&origins, "fedcm-origin", "FedCM の許可オリジン（scheme://host[:port]。繰り返せる。指定した一覧が全部になる）")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *id == "" || len(origins) == 0 {
		log.Error("oidc client update: --id と --fedcm-origin が要る")
		return 2
	}
	cfg, err := load()
	if err != nil {
		log.Error("config", "err", err)
		return 1
	}
	if err := app.OIDCClientSetFedCM(context.Background(), cfg, log, *id, origins); err != nil {
		log.Error("oidc client update", "err", err)
		return 1
	}
	fmt.Println("updated fedcm origins of oidc client", *id)
	return 0
}

// multi は繰り返せるフラグ。
type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }
