package pg

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/db"
	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
)

// 2台のサーバー（別のプール）を、同じ PostgreSQL の NOTIFY でつなぐ。片方の書き込みが両方の購読者に届くことを確かめる（16-FR-31）。
func TestHubDeliversAcrossReplicas(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	poolA := testdb.New(t, true)
	poolB, err := db.Open(ctx, poolA.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(poolB.Close)
	hubA := &Hub{Pool: poolA}
	hubB := &Hub{Pool: poolB}
	go hubA.Run(ctx)
	go hubB.Run(ctx)
	subA, err := hubA.Subscribe(uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	subB, err := hubB.Subscribe(uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	// LISTEN がつながるまで、台 A で書き込みの通知を送り続ける（つながる前の通知は届かないため）
	writer := &Store{R: tx.NewRunner(poolA)}
	gotA, gotB := false, false
	deadline := time.After(10 * time.Second)
	for !(gotA && gotB) {
		err := writer.R.Run(ctx, func(ctx context.Context) error { return writer.Notify(ctx, "update", 1) })
		if err != nil {
			t.Fatal(err)
		}
		select {
		case <-subA.C:
			gotA = true
		case <-subB.C:
			gotB = true
		case <-time.After(100 * time.Millisecond):
		case <-deadline:
			t.Fatalf("delivery not seen: A=%v B=%v", gotA, gotB)
		}
	}
	if !gotA || !gotB {
		// 片方は先に受けたので、もう一方の受信を待つ
		for !(gotA && gotB) {
			select {
			case <-subA.C:
				gotA = true
			case <-subB.C:
				gotB = true
			case <-deadline:
				t.Fatalf("delivery not seen: A=%v B=%v", gotA, gotB)
			}
		}
	}
}

// LISTEN の接続が切れても、つなぎ直して届くようになる（16-FR-31: 切れたらつなぎ直す）。
func TestHubReconnectsAfterListenDrops(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	pool := testdb.New(t, true)
	hub := &Hub{Pool: pool}
	go hub.Run(ctx)
	sub, err := hub.Subscribe(uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	writer := &Store{R: tx.NewRunner(pool)}
	notifyUntil := func(ch <-chan struct{}) {
		t.Helper()
		deadline := time.After(10 * time.Second)
		for {
			if err := writer.R.Run(ctx, func(ctx context.Context) error { return writer.Notify(ctx, "update", 1) }); err != nil {
				t.Fatal(err)
			}
			select {
			case <-ch:
				return
			case <-time.After(100 * time.Millisecond):
			case <-deadline:
				t.Fatal("no delivery")
			}
		}
	}
	notifyUntil(sub.C)
	// LISTEN の接続を切る（サーバー側から終わらせる）
	var killed int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT pg_terminate_backend(pid) FROM pg_stat_activity
WHERE query ILIKE 'LISTEN %' AND pid <> pg_backend_pid()) AS k`).Scan(&killed); err != nil {
		t.Fatal(err)
	}
	if killed == 0 {
		t.Fatal("no LISTEN connection to drop")
	}
	// 切れたあとは、つなぎ直した直後に画面へ取り直すように知らせ、その後の通知も届く
	notifyUntil(sub.C)
}

func TestHubLimits(t *testing.T) {
	hub := &Hub{}
	me := uuid.New()
	var subs []*Sub
	for i := 0; i < MaxPerPerson; i++ {
		s, err := hub.Subscribe(me)
		if err != nil {
			t.Fatalf("subscribe %d: %v", i, err)
		}
		subs = append(subs, s)
	}
	if _, err := hub.Subscribe(me); err != ErrTooMany {
		t.Fatalf("over the per-person limit: err = %v, want ErrTooMany", err)
	}
	// ほかの人には影響しない
	if _, err := hub.Subscribe(uuid.New()); err != nil {
		t.Fatalf("other person: %v", err)
	}
	// 1本外すと、また開ける
	hub.Unsubscribe(subs[0])
	if _, err := hub.Subscribe(me); err != nil {
		t.Fatalf("after unsubscribe: %v", err)
	}
	// 全体の上限
	hub2 := &Hub{}
	for i := 0; i < MaxTotal; i++ {
		if _, err := hub2.Subscribe(uuid.New()); err != nil {
			t.Fatalf("total %d: %v", i, err)
		}
	}
	if _, err := hub2.Subscribe(uuid.New()); err != ErrTooMany {
		t.Fatalf("over the total limit: err = %v, want ErrTooMany", err)
	}
}

func TestHubCloseEndsSubscriptions(t *testing.T) {
	hub := &Hub{}
	s, err := hub.Subscribe(uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	hub.Close()
	select {
	case <-s.Gone:
	default:
		t.Fatal("Close should end the subscription")
	}
	if _, err := hub.Subscribe(uuid.New()); err == nil {
		t.Fatal("subscribe after Close should fail")
	}
}
