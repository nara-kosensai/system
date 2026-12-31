// Package testdb は結合テスト用に、使い捨てのデータベースを作る。
// TEST_DATABASE_URL が未設定ならテストを飛ばす（CI では PostgreSQL のサービスで設定する）。
package testdb

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	neturl "net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/db"
)

// New は空のデータベースを作り、そのプールを返す。migrate が真なら services/system のマイグレーションを適用する。
// 移行の間の互換のための入口（services/system の既存のテスト）。新しいサービスは NewWith で自分の FS を渡す。
func New(t *testing.T, migrate bool) *pgxpool.Pool {
	t.Helper()
	var fsys fs.FS
	if migrate {
		fsys = Migrations(t)
	}
	return NewWith(t, fsys)
}

// NewWith は空のデータベースを作り、そのプールを返す。fsys が nil でなければ、そのマイグレーション（goose の SQL）を適用する。
// 各サービスは自分の db/migrations を渡す（共通の部品から特定のサービスのディレクトリを読まない）。
func NewWith(t *testing.T, fsys fs.FS) *pgxpool.Pool {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL が未設定のため、DB を使うテストを飛ばします")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	name := "t_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	u, err := neturl.Parse(base)
	if err != nil || strings.Trim(u.Path, "/") == "" {
		t.Fatalf("TEST_DATABASE_URL にデータベース名を入力してください: %s", base)
	}
	u.Path = "/" + name
	url := u.String()
	pool, err := db.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(ctx, fmt.Sprintf("DROP DATABASE %s WITH (FORCE)", name))
		_ = admin.Close(ctx)
	})
	if fsys != nil {
		if _, err := db.Up(ctx, pool, fsys); err != nil {
			t.Fatal(err)
		}
	}
	return pool
}

// NewAppRole は owner と同じデータベースに、hr_app へ SET ROLE するプールを作る。RLS（09-FR-20）を効かせて試すためのもの。
// 主体は、借りるときの ctx（tx.WithActor や tx.WithSystem）で決まる。
func NewAppRole(t *testing.T, owner *pgxpool.Pool) *pgxpool.Pool {
	t.Helper()
	cfg := owner.Config()
	db.WithHooks(cfg, "hr_app")
	p, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// Migrations は services/system の SQL マイグレーション（services/system/db/migrations）を返す。
// 移行の間だけ New（互換の入口）が使う。services/system が NewWith を使うように切り替えたら消す。
// 共通の部品のテストも監査の表など KOS のスキーマを使うので、リポジトリの中のディレクトリを読む
// （共通の部品から KOS の Go コードは import しない）。
func Migrations(t *testing.T) fs.FS {
	t.Helper()
	dir, err := findUp("services/system/db/migrations")
	if err != nil {
		t.Fatal(err)
	}
	return os.DirFS(dir)
}

// findUp はカレントディレクトリから上へたどり、rel にあるディレクトリの絶対パスを返す
func findUp(rel string) (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		p := filepath.Join(dir, rel)
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			return p, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("testdb: " + rel + " が見つかりません")
		}
		dir = parent
	}
}
