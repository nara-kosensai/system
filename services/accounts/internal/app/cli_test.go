package app

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/services/accounts/db/migrations"
	"github.com/fumikun/hr/services/accounts/internal/config"
)

// accounts admin grant は、メールの形が悪いものを DB に触る前に拒む。
func TestGrantAdminRejectsBadEmail(t *testing.T) {
	cfg := &config.Config{DatabaseURL: "postgres://127.0.0.1:1/none?sslmode=disable"}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, email := range []string{"", "no-at-sign", "   "} {
		if err := GrantAdmin(context.Background(), cfg, log, email); err == nil {
			t.Fatalf("%q が通った", email)
		}
	}
}

// 最初の管理者を作る（DB の実際の SQL を通す）。既にいる人は管理者にするだけで、名前は変えない。
func TestGrantAdminCreatesAndPromotes(t *testing.T) {
	pool := testdb.NewWith(t, migrations.FS)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.Background()
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := grantAdminWith(ctx, pool, log, "First@Example.Test", now); err != nil {
		t.Fatal(err)
	}
	var isAdmin, active bool
	var name string
	if err := pool.QueryRow(ctx, `SELECT is_admin, status = 'active', display_name FROM account WHERE email = 'first@example.test'`).Scan(&isAdmin, &active, &name); err != nil {
		t.Fatal(err)
	}
	if !isAdmin || !active || name != "first" {
		t.Fatalf("新しい管理者: admin=%v active=%v name=%q", isAdmin, active, name)
	}
	// 既にいる人（停止中）を管理者にしても、停止は解けない
	if _, err := pool.Exec(ctx, `INSERT INTO account (id, email, display_name, status, is_admin, activated_at, created_at, updated_at) VALUES (gen_random_uuid(), 'old@example.test', 'old', 'suspended', false, $1, $1, $1)`, now); err != nil {
		t.Fatal(err)
	}
	if err := grantAdminWith(ctx, pool, log, "old@example.test", now); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT is_admin, status FROM account WHERE email = 'old@example.test'`).Scan(&isAdmin, &name); err != nil {
		t.Fatal(err)
	}
	if !isAdmin || name != "suspended" {
		t.Fatalf("既存の人: admin=%v status=%q", isAdmin, name)
	}
}
