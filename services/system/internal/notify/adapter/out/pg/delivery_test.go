package pg_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/notify/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/notify/app"
)

// 受信箱のメール配信（12-FR-10・11）: 項目を入れると保留になり、送ると sent になって二度送られない。
func TestEmailDeliveryRoundTrip(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	svc := &app.Service{Store: s, Now: time.Now}
	ctx := context.Background()
	person := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'mail@example.test', 'p', 'student')`, person); err != nil {
		t.Fatal(err)
	}
	id, err := svc.Add(ctx, app.NewItem{PersonID: person, Kind: "notice", Title: "お知らせ", Source: "directory"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	// 通常のメールは15分の待ちがあるので、いま送るのは Push だけ
	ids, err := s.DueIDs(ctx, now, 10)
	if err != nil || len(ids) != 1 {
		t.Fatalf("due now (push only, email is held): %v %v", ids, err)
	}
	if later, _ := s.DueIDs(ctx, now.Add(16*time.Minute), 10); len(later) != 2 {
		t.Fatalf("due after the hold (email and push): %v", later)
	}
	var p app.Pending
	err = s.InTx(ctx, func(ctx context.Context) error {
		var ok bool
		var err error
		p, ok, err = s.Lock(ctx, ids[0], now)
		if err != nil || !ok {
			t.Fatalf("lock: ok=%v err=%v", ok, err)
		}
		if p.Title != "お知らせ" || p.Channel == "" {
			t.Fatalf("pending: %+v", p)
		}
		return s.Mark(ctx, p.ID, "sent", 1, now, "", now)
	})
	if err != nil {
		t.Fatal(err)
	}
	if ids, _ := s.DueIDs(ctx, now.Add(time.Hour), 10); len(ids) != 1 {
		t.Fatal("only the unsent channel may stay due")
	}
	sub := app.Subscription{ID: uuid.New(), Endpoint: "https://fcm.googleapis.com/x", P256dh: "p", Auth: "a"}
	if err := s.SaveSubscription(ctx, person, sub, now); err != nil {
		t.Fatal(err)
	}
	subs, err := s.Subscriptions(ctx, person)
	if err != nil || len(subs) != 1 {
		t.Fatalf("subscriptions: %v %v", subs, err)
	}
	if err := s.RemoveSubscription(ctx, person, sub.Endpoint); err != nil {
		t.Fatal(err)
	}
	_ = id
}

// 経路の設定は、書いたとおりに読める。書いていない人は既定（両方送る）。
func TestInboxPrefsRoundTrip(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	person := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'pref@example.test', 'p', 'student')`, person); err != nil {
		t.Fatal(err)
	}
	if p, err := s.Prefs(ctx, person); err != nil || p != app.DefaultPrefs {
		t.Fatalf("default: %+v %v", p, err)
	}
	if err := s.SetPrefs(ctx, person, app.Prefs{Email: false, Push: true}); err != nil {
		t.Fatal(err)
	}
	if p, err := s.Prefs(ctx, person); err != nil || p != (app.Prefs{Email: false, Push: true}) {
		t.Fatalf("after set: %+v %v", p, err)
	}
}
