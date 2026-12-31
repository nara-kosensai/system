package app

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/db"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/accounts/internal/config"
	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
	oidcpg "github.com/fumikun/hr/services/accounts/internal/oidc/adapter/out/pg"
	oidcapp "github.com/fumikun/hr/services/accounts/internal/oidc/app"
)

// GrantAdmin は人を管理者にする（accounts admin grant）。マイグレーション済みの DB に対して使う。
// 人がいなければ、そのメールで有効な人を作る（表示名はメールの @ より前）。いる人は管理者にするだけで、
// 停止や退職の状態は変えない（停止中の人を CLI で静かに戻さないため）。
func GrantAdmin(ctx context.Context, cfg *config.Config, log *slog.Logger, email string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || !strings.Contains(email, "@") {
		return domain.ErrInvalid
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	return grantAdminWith(ctx, pool, log, email, time.Now())
}

// grantAdminWith は GrantAdmin の本体（プールを受け取る。試験で使う）。
func grantAdminWith(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, email string, now time.Time) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || !strings.Contains(email, "@") {
		return domain.ErrInvalid
	}
	r := tx.NewRunner(pool)
	return r.Run(tx.WithSystem(ctx), func(ctx context.Context) error {
		q, _ := tx.From(ctx)
		if q == nil {
			return errors.New("no transaction")
		}
		name := email[:strings.Index(email, "@")]
		_, err := q.Exec(ctx, `INSERT INTO account (id, email, display_name, status, is_admin, admin_since, activated_at, created_at, updated_at)
VALUES (gen_random_uuid(), $1, $2, 'active', true, $3, $3, $3, $3)
ON CONFLICT (email) DO UPDATE SET is_admin = true, admin_since = COALESCE(account.admin_since, EXCLUDED.admin_since),
  version = account.version + 1, updated_at = EXCLUDED.updated_at`,
			email, name, now)
		if err != nil {
			return err
		}
		log.InfoContext(ctx, "admin granted", "email_domain", email[strings.Index(email, "@"):])
		return nil
	})
}

// OIDCClientSetFedCM は、クライアントの FedCM の許可オリジンを置き換える（CLI。二者承認を通さない運用の修正）。
func OIDCClientSetFedCM(ctx context.Context, cfg *config.Config, log *slog.Logger, id string, origins []string) error {
	if cfg.DatabaseURL == "" {
		return errors.New("ACCOUNTS_DATABASE_URL is not set")
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	r := tx.NewRunner(pool)
	svc := &oidcapp.Service{Store: oidcpg.NewStore(r), Runner: r, Origin: cfg.IDOrigin(), Log: log}
	if err := svc.SetFedCMOrigins(ctx, id, origins); err != nil {
		return err
	}
	log.InfoContext(ctx, "oidc client fedcm origins set", "client_id", id, "origins", len(origins))
	return nil
}

// OIDCClientAdd は OIDC のクライアントを作る（CLI。二者承認を通さない。最初の登録だけに使う）。
// ifMissing が真なら、同じ ID の登録が既にあるときは何もせず created = false を返す（開発の準備を何度しても安全に）。
func OIDCClientAdd(ctx context.Context, cfg *config.Config, log *slog.Logger, in oidcapp.ClientInput, ifMissing bool) (created bool, err error) {
	if cfg.DatabaseURL == "" {
		return false, errors.New("ACCOUNTS_DATABASE_URL is not set")
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return false, err
	}
	defer pool.Close()
	r := tx.NewRunner(pool)
	svc := &oidcapp.Service{Store: oidcpg.NewStore(r), Runner: r, Origin: cfg.IDOrigin(), Log: log}
	if err := svc.BootstrapClient(ctx, in); err != nil {
		if ifMissing && errors.Is(err, oidcapp.ErrConflict) {
			log.InfoContext(ctx, "oidc client already exists", "client_id", in.ID)
			return false, nil
		}
		return false, err
	}
	log.InfoContext(ctx, "oidc client added", "client_id", in.ID, "service", in.Service)
	return true, nil
}
