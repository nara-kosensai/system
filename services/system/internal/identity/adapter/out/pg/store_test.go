package pg_test

import (
	"context"
	"testing"
	"time"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	idpg "github.com/fumikun/hr/services/system/internal/identity/adapter/out/pg"
)

func TestCleanupPreSessions(t *testing.T) {
	pool := testdb.New(t, true)
	s := idpg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	now := time.Now()
	if _, err := pool.Exec(ctx, `INSERT INTO pre_session (token_hash, expires_at) VALUES ('\x01', $1), ('\x02', $2)`, now.Add(-time.Minute), now.Add(time.Minute)); err != nil {
		t.Fatal(err)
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
