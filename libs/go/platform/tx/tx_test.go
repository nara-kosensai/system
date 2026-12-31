package tx_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
)

func TestRunCommitRollbackAndLocals(t *testing.T) {
	ctx := context.Background()
	r := tx.NewRunner(testdb.New(t, true))
	pid := uuid.New()
	actx := tx.WithActor(ctx, tx.Actor{PersonID: pid, IsStaff: true})

	var gotPID, gotStaff, gotAdmin string
	err := r.Run(actx, func(ctx context.Context) error {
		if _, err := r.Querier(ctx).Exec(ctx, `INSERT INTO settings (key, value) VALUES ('a', '1')`); err != nil {
			return err
		}
		// 入れ子は同じトランザクション
		return r.Run(ctx, func(ctx context.Context) error {
			return r.Querier(ctx).QueryRow(ctx, `SELECT current_setting('app.person_id'), current_setting('app.is_staff'), current_setting('app.is_admin')`).Scan(&gotPID, &gotStaff, &gotAdmin)
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotPID != pid.String() || gotStaff != "true" || gotAdmin != "false" {
		t.Fatalf("locals = %s %s %s", gotPID, gotStaff, gotAdmin)
	}
	// SET LOCAL 相当なので、トランザクションの外には残らない
	var after string
	_ = r.Pool.QueryRow(ctx, `SELECT coalesce(current_setting('app.person_id', true), '')`).Scan(&after)
	if after != "" {
		t.Fatalf("トランザクションの外に person_id が残った: %q", after)
	}

	boom := errors.New("boom")
	if err := r.Run(ctx, func(ctx context.Context) error {
		_, _ = r.Querier(ctx).Exec(ctx, `INSERT INTO settings (key, value) VALUES ('b', '1')`)
		return boom
	}); !errors.Is(err, boom) {
		t.Fatal(err)
	}
	var n int
	_ = r.Pool.QueryRow(ctx, `SELECT count(*) FROM settings`).Scan(&n)
	if n != 1 {
		t.Fatalf("ロールバックされていない: %d", n)
	}
}
