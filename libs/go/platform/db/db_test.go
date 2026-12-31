package db_test

import (
	"context"
	"errors"
	"testing"

	"github.com/fumikun/hr/libs/go/platform/db"
	"github.com/fumikun/hr/libs/go/platform/testdb"
)

func TestUpCreatesLegacyAndPlatformTables(t *testing.T) {
	ctx := context.Background()
	p := testdb.New(t, true)
	for _, tbl := range []string{"users", "settings", "buddycom_accounts", "outbox_events", "outbox_deliveries"} {
		var ok bool
		if err := p.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", "public."+tbl).Scan(&ok); err != nil || !ok {
			t.Errorf("%s がない (%v)", tbl, err)
		}
	}
	pending, err := db.Pending(ctx, p, testdb.Migrations(t))
	if err != nil || pending {
		t.Fatalf("pending=%v err=%v", pending, err)
	}
}

// Drizzle で 0017 まで作った既存の DB を、baseline で goose に引き継げる。
func TestBaselineOnLegacyDatabase(t *testing.T) {
	ctx := context.Background()
	p := testdb.New(t, false)
	if err := db.Baseline(ctx, p, testdb.Migrations(t)); !errors.Is(err, db.ErrNotLegacy) {
		t.Fatalf("空の DB を baseline できてしまう: %v", err)
	}
	// Drizzle の migrate と同じ状態を作る（00001 は Drizzle の 0000〜0017 をつないだもの）
	if _, err := db.UpTo(ctx, p, testdb.Migrations(t), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Exec(ctx, `DROP TABLE goose_db_version`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Exec(ctx, `CREATE SCHEMA drizzle; CREATE TABLE drizzle.__drizzle_migrations (id serial, hash text, created_at bigint)`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Exec(ctx, `INSERT INTO drizzle.__drizzle_migrations (hash) SELECT 'h' FROM generate_series(1, 17)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Baseline(ctx, p, testdb.Migrations(t)); !errors.Is(err, db.ErrDrizzleBehind) {
		t.Fatalf("0017 未満で baseline できてしまう: %v", err)
	}
	_, _ = p.Exec(ctx, `INSERT INTO drizzle.__drizzle_migrations (hash) VALUES ('h')`)
	for range 2 { // 2回呼んでもよい
		if err := db.Baseline(ctx, p, testdb.Migrations(t)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Up(ctx, p, testdb.Migrations(t)); err != nil {
		t.Fatalf("baseline の後の up: %v", err)
	}
	var ok bool
	_ = p.QueryRow(ctx, "SELECT to_regclass('public.outbox_events') IS NOT NULL").Scan(&ok)
	if !ok {
		t.Fatal("baseline の後に 00002 が適用されていない")
	}
}
