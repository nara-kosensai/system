package pg_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/fumikun/hr/libs/go/audit/adapter/out/pg"
	"github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
)

// TestChainAndTamper は連鎖が合うこと、書き換えが見つかることを確かめる（09-FR-42・44）
func TestChainAndTamper(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t, true)
	r := auditpg.NewRecorder(tx.NewRunner(pool), clock.System{}, idgen.V7{})
	for i := range 3 {
		if err := r.Record(ctx, port.Event{ActorPersonID: uuid.New(), Action: "x.y", ResourceKind: "k", ResourceID: "1", IP: "192.0.2.77",
			Changes: map[string]any{"n": i, "b": "c"}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Record(ctx, port.Event{Action: "anon", Result: "denied"}); err != nil {
		t.Fatal(err)
	}
	v := auditpg.NewVerifier(tx.NewRunner(pool))
	if res, err := v.Verify(ctx, time.Now().AddDate(1, 0, 0)); err != nil || !res.OK || res.Checked != 4 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	var ip string
	_ = pool.QueryRow(ctx, `SELECT host(ip_prefix) FROM audit_event WHERE seq = 1`).Scan(&ip)
	if ip != "192.0.2.0" {
		t.Errorf("IP が丸められていない: %s", ip)
	}
	// アプリからは書き換えられない
	if _, err := pool.Exec(ctx, `UPDATE audit_event SET action = 'z' WHERE seq = 2`); err == nil {
		t.Fatal("操作履歴を書き換えられた")
	}
	// DB を直接いじられたら（トリガーを外して）、検証で見つかる
	_, _ = pool.Exec(ctx, `ALTER TABLE audit_event DISABLE TRIGGER audit_event_guard; UPDATE audit_event SET action = 'z' WHERE seq = 2`)
	_, _ = pool.Exec(ctx, `ALTER TABLE audit_event ENABLE TRIGGER audit_event_guard`)
	if res, _ := v.Verify(ctx, time.Now().AddDate(1, 0, 0)); res.OK || res.FirstBadSeq != 2 {
		t.Fatalf("改ざんの位置 = %+v", res)
	}
}
