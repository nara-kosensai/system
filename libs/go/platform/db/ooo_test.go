package db_test

import (
	"context"
	"testing"

	"github.com/fumikun/hr/libs/go/platform/db"
	"github.com/fumikun/hr/libs/go/platform/testdb"
)

// 後から入った低い番号のマイグレーション（out-of-order）も、適用できること。
// 38 を「未適用」にして、その効果（列）も消した DB で up すると、38 が入り直す。
func TestUpAppliesMissingLowerVersion(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `ALTER TABLE requirement DROP COLUMN respondent_scope`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM goose_db_version WHERE version_id = 38`); err != nil {
		t.Fatal(err)
	}
	res, err := db.UpWithBaseline(ctx, pool, testdb.Migrations(t))
	if err != nil {
		t.Fatalf("out-of-order の up: %v", err)
	}
	found := false
	for _, r := range res {
		if r.Source.Version == 38 {
			found = true
		}
	}
	if !found {
		t.Fatal("38 が入り直していない")
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'requirement' AND column_name = 'respondent_scope'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("列が戻っていない: %d %v", n, err)
	}
}
