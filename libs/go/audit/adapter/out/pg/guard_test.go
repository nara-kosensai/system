package pg_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/fumikun/hr/libs/go/audit/adapter/out/pg"
	auditapp "github.com/fumikun/hr/libs/go/audit/app"
	"github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
)

var t0 = time.Date(2020, 1, 1, 10, 0, 0, 0, time.UTC)

// recordDays は1日ずつずらして n 件書く（at は t0 から）。
func recordDays(t *testing.T, r *auditpg.Recorder, f *clock.Fake, n int, e port.Event) {
	t.Helper()
	for range n {
		if err := r.Record(context.Background(), e); err != nil {
			t.Fatal(err)
		}
		f.Advance(24 * time.Hour)
	}
}

// TestGuardBlocksUpdateAndDelete は、アプリの経路では書き換えも削除もできないこと（09-FR-43）を確かめる
func TestGuardBlocksUpdateAndDelete(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t, true)
	f := clock.NewFake(t0)
	r := auditpg.NewRecorder(tx.NewRunner(pool), f, idgen.V7{})
	recordDays(t, r, f, 2, port.Event{Action: "x.y", ResourceKind: "k", ResourceID: "1"})

	if _, err := pool.Exec(ctx, `UPDATE audit_event SET action = 'z'`); err == nil || !strings.Contains(err.Error(), "追記だけ") {
		t.Fatalf("UPDATE が拒まれていない: %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM audit_event`); err == nil {
		t.Fatal("設定なしの DELETE が通った")
	}
	// 消去の設定はトランザクションの中だけで効く
	tx1, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx1.Exec(ctx, `SET LOCAL app.audit_purge = 'on'`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx1.Exec(ctx, `DELETE FROM audit_event WHERE seq = 1`); err != nil {
		t.Fatalf("消去の設定でも DELETE が拒まれた: %v", err)
	}
	if err := tx1.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM audit_event WHERE seq = 2`); err == nil {
		t.Fatal("設定が残って DELETE が通った")
	}
	if _, err := pool.Exec(ctx, `UPDATE audit_event SET action = 'z' WHERE seq = 2`); err == nil {
		t.Fatal("消去のあとで UPDATE が通った")
	}
}

// TestPurgeKeepsChainValid は、5年を過ぎた分だけ消し、残りの連鎖が合うことを確かめる（09-FR-46・44）
func TestPurgeKeepsChainValid(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t, true)
	f := clock.NewFake(t0)
	r := auditpg.NewRecorder(tx.NewRunner(pool), f, idgen.V7{})
	recordDays(t, r, f, 5, port.Event{Action: "x.y", ResourceKind: "k", ResourceID: "1"})
	p := auditpg.NewPurger(tx.NewRunner(pool))
	// 5年後の今日。最初の3件（t0・t0+1日・t0+2日）が期限を過ぎる
	now := t0.AddDate(5, 0, 2).Add(time.Second)

	counts, err := p.Purge(ctx, now, true)
	if err != nil || counts["audit_event"] != 3 {
		t.Fatalf("dry run: %v %v", counts, err)
	}
	var n int64
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM audit_event`).Scan(&n)
	if n != 5 {
		t.Fatalf("dry run で消えた: %d", n)
	}
	if counts, err = p.Purge(ctx, now, false); err != nil || counts["audit_event"] != 3 {
		t.Fatalf("purge: %v %v", counts, err)
	}
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM audit_event`).Scan(&n)
	if n != 2 {
		t.Fatalf("残り: %d", n)
	}
	res, err := auditpg.NewVerifier(tx.NewRunner(pool)).Verify(ctx, time.Now().AddDate(10, 0, 0))
	if err != nil || !res.OK || res.Checked != 2 || res.LastSeq != 5 {
		t.Fatalf("消去のあとの検証: %+v %v", res, err)
	}
}

// TestQueryFilters は管理者の絞り込み（admin_since）と、本人の記録（09-FR-45）を確かめる
func TestQueryFilters(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t, true)
	f := clock.NewFake(t0)
	r := auditpg.NewRecorder(tx.NewRunner(pool), f, idgen.V7{})
	alice, bob := uuid.New(), uuid.New()
	recordDays(t, r, f, 1, port.Event{ActorPersonID: alice, Action: "a.one", ResourceKind: "k", ResourceID: "1"})
	recordDays(t, r, f, 1, port.Event{ActorPersonID: bob, Action: "b.two", ResourceKind: "k", ResourceID: "2"})
	recordDays(t, r, f, 1, port.Event{ActorPersonID: bob, Action: "c.three", ResourceKind: "person", ResourceID: alice.String()})
	store := auditpg.NewQueryStore(tx.NewRunner(pool))
	svc := &auditapp.Service{Store: store}

	// 管理者になったのが2日目の朝なら、2日目以降の2件だけ見える（新しい順）
	since := t0.Add(24 * time.Hour)
	evs, err := svc.Search(ctx, &since, auditapp.Search{})
	if err != nil || len(evs) != 2 || evs[0].Action != "c.three" || evs[1].Action != "b.two" {
		t.Fatalf("admin_since: %+v %v", evs, err)
	}
	if evs, _ = svc.Search(ctx, nil, auditapp.Search{}); len(evs) != 0 {
		t.Fatalf("admin_since がなければ何も見せない: %d", len(evs))
	}
	if evs, _ = svc.Search(ctx, &t0, auditapp.Search{Action: "a.one"}); len(evs) != 1 {
		t.Fatalf("action の絞り込み: %d", len(evs))
	}
	if evs, _ = svc.Search(ctx, &t0, auditapp.Search{Actor: &bob}); len(evs) != 2 {
		t.Fatalf("actor の絞り込み: %d", len(evs))
	}
	if evs, _ = svc.Search(ctx, &t0, auditapp.Search{Limit: 1}); len(evs) != 1 || evs[0].Action != "c.three" {
		t.Fatalf("上限: %+v", evs)
	}
	// 本人: 自分が主体の1件と、自分が資源の1件
	mine, err := svc.Mine(ctx, alice, 0, 0)
	if err != nil || len(mine) != 2 || mine[0].Action != "c.three" || mine[1].Action != "a.one" {
		t.Fatalf("mine: %+v %v", mine, err)
	}
	if mine, _ = svc.Mine(ctx, alice, mine[0].Seq, 0); len(mine) != 1 || mine[0].Action != "a.one" {
		t.Fatalf("mine の続き: %+v", mine)
	}
	if mine, _ = svc.Mine(ctx, uuid.New(), 0, 0); len(mine) != 0 {
		t.Fatalf("ほかの人の記録が見えた: %d", len(mine))
	}
}
