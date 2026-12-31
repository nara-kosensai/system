package pg_test

import (
	"context"
	"github.com/fumikun/hr/services/accounts/db/migrations"
	"testing"
	"time"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	idpg "github.com/fumikun/hr/services/accounts/internal/identity/adapter/out/pg"
)

func TestCleanupAndRateLimit(t *testing.T) {
	pool := testdb.NewWith(t, migrations.FS)
	s := idpg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	now := time.Now()
	if _, err := pool.Exec(ctx, `INSERT INTO pre_session (token_hash, expires_at) VALUES ('\x01', $1), ('\x02', $2)`, now.Add(-time.Minute), now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		n, err := s.Hit(ctx, "k", 15*time.Minute, now)
		if err != nil || n != i {
			t.Fatalf("hit %d: %d %v", i, n, err)
		}
	}
	if err := s.Cleanup(ctx, now); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM pre_session`).Scan(&n)
	if n != 1 {
		t.Fatalf("pre_session left: %d", n)
	}
}
