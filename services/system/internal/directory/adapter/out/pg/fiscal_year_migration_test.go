package pg_test

import (
	"context"
	"testing"

	"github.com/fumikun/hr/libs/go/platform/db"
	"github.com/fumikun/hr/libs/go/platform/testdb"
)

// 00110 は、年度の「第N回」を西暦にする。1件の西暦が分かれば、残りは同じ差でずらす。
func TestMigration00110MakesFiscalYearsWestern(t *testing.T) {
	for name, c := range map[string]struct{ rows, want string }{
		"名前の年度": {`(gen_random_uuid(), 60, '2026年度 高専祭', '{2026-10-31}', NULL, true, now()), (gen_random_uuid(), 59, '前回', '{}', NULL, false, now())`,
			"2025=2025年度 2026=2026年度"},
		"会期の初日（1〜3月は前の年度）": {`(gen_random_uuid(), 1, '第1回', '{2027-02-01}', NULL, true, now()), (gen_random_uuid(), 2, '次', '{}', NULL, false, now())`,
			"2026=2026年度 2027=2027年度"},
		"準備の開始":        {`(gen_random_uuid(), 3, '高専祭', '{}', '2026-12-01', false, now())`, "2026=2026年度"},
		"手がかりなし（60回）":  {`(gen_random_uuid(), 61, '高専祭', '{}', NULL, true, now())`, "2027=2027年度"},
		"手がかりなし（小さい回）": {`(gen_random_uuid(), 1, '高専祭', '{}', NULL, true, '2027-01-10Z')`, "2026=2026年度"},
		"すでに西暦": {`(gen_random_uuid(), 2026, '高専祭', '{2026-10-31}', NULL, true, now()), (gen_random_uuid(), 9100, '開発用の年度', '{}', NULL, false, now())`,
			"2026=2026年度 9100=開発用の年度"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			pool, fsys := testdb.NewWith(t, nil), testdb.Migrations(t)
			if _, err := db.UpTo(ctx, pool, fsys, 109); err != nil {
				t.Fatalf("up to 109: %v", err)
			}
			if _, err := pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name, days, prep_from, is_current, created_at) VALUES `+c.rows); err != nil {
				t.Fatal(err)
			}
			if _, err := db.UpTo(ctx, pool, fsys, 110); err != nil {
				t.Fatalf("up to 110: %v", err)
			}
			var got string
			if err := pool.QueryRow(ctx, `SELECT string_agg(number || '=' || name, ' ' ORDER BY number) FROM fiscal_year`).Scan(&got); err != nil || got != c.want {
				t.Fatalf("got %q %v, want %q", got, err, c.want)
			}
		})
	}
}
