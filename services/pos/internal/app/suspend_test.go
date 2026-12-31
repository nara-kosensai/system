package app

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/fumikun/hr/libs/go/audit/adapter/out/pg"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/outbox"
	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	pospg "github.com/fumikun/hr/services/pos/internal/pos/adapter/out/pg"
	posapp "github.com/fumikun/hr/services/pos/internal/pos/app"
	posdomain "github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// TestSuspendedSubscriber は、KOS が中継した参加の停止で店舗を休止にする購読者を確かめる（21-FR-75）。
// 同じ通知が二度届いても結果は同じ（不採択は KOS の中継が落とす。services/system の試験）。
func TestSuspendedSubscriber(t *testing.T) {
	pool := testdb.New(t, true)
	r := tx.NewRunner(pool)
	c := clock.NewFake(time.Date(2027, 11, 3, 1, 0, 0, 0, time.UTC))
	st := pospg.NewStore(r)
	svc := &posapp.Service{Store: st, Mobile: st, Runner: r, Clock: c, IDs: idgen.V7{}, Audit: auditpg.NewRecorder(r, c, idgen.V7{})}
	ctx := tx.WithSystem(context.Background())

	open := posdomain.ShopOpen
	pid, other := uuid.New(), uuid.New()
	sh, err := svc.CreateShop(ctx, posapp.Actor{Committee: true}, posapp.NewShop{Code: "suspend-test", Name: "停止の店", ParticipationID: &pid})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateShop(ctx, posapp.Actor{Committee: true}, sh.ID, 1, posapp.ShopPatch{Status: &open}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateShop(ctx, posapp.Actor{Committee: true}, posapp.NewShop{Code: "other-p", Name: "ほか", ParticipationID: &other}); err != nil {
		t.Fatal(err)
	}

	sub := suspendedSubscriber{svc: svc}
	if sub.Topic() != "pos.participation.suspended" {
		t.Fatalf("購読する話題: %s", sub.Topic())
	}
	event := func(participation uuid.UUID) outbox.Event {
		b, _ := json.Marshal(map[string]any{"participationId": participation})
		return outbox.Event{Topic: sub.Topic(), Payload: b}
	}
	status := func() (posdomain.ShopStatus, int) {
		t.Helper()
		got, err := st.Shop(ctx, sh.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got.Status, got.Version
	}

	// 停止で休止になる
	if err := sub.Handle(ctx, event(pid)); err != nil {
		t.Fatal(err)
	}
	s, v := status()
	if s != posdomain.ShopPaused || v != 3 {
		t.Fatalf("停止の後: %s 版 %d", s, v)
	}
	// 同じ通知が届いても、版は変わらない（冪等）
	if err := sub.Handle(ctx, event(pid)); err != nil {
		t.Fatal(err)
	}
	if s2, v2 := status(); s2 != posdomain.ShopPaused || v2 != v {
		t.Fatalf("二度目で変わった: %s 版 %d", s2, v2)
	}
	// 店舗のない参加の停止は何もしない。壊れた通知は捨てる
	if err := sub.Handle(ctx, event(uuid.New())); err != nil {
		t.Fatalf("店舗のない参加: %v", err)
	}
	if err := sub.Handle(ctx, outbox.Event{Topic: sub.Topic(), Payload: json.RawMessage(`{"participationId":"x"`)}); err != nil {
		t.Fatalf("壊れた通知: %v", err)
	}
}
