package app_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/outbox"
	"github.com/fumikun/hr/libs/go/platform/tx"
)

// POS（services/pos）は別のプロセスで、DB は共用。ここは KOS の側のつなぎ（イベント・セッション）を確かめる。

// TestPOSBridgeEvents は、KOS が pos. のイベントを取らず、参加の停止を中継し、お知らせを宛先ごとに一度だけ受信箱へ入れることを確かめる。
func TestPOSBridgeEvents(t *testing.T) {
	srv, pool := goAuthServerSrv(t, false, nil)
	ctx := tx.WithSystem(t.Context())
	r := tx.NewRunner(pool)
	ob := outbox.NewStore(idgen.V7{}, clock.System{})
	count := func(sql string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	var a, b uuid.UUID
	for email, dst := range map[string]*uuid.UUID{"a@example.test": &a, "b@example.test": &b} {
		if _, err := pool.Exec(ctx, `INSERT INTO users (email, name) VALUES ($1, $1)`, email); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `SELECT id FROM person WHERE email = $1`, email).Scan(dst); err != nil {
			t.Fatal(err)
		}
	}
	suspended, rejected := uuid.New(), uuid.New()
	if err := r.Run(ctx, func(ctx context.Context) error {
		for _, e := range []struct {
			topic   string
			id      uuid.UUID
			payload any
		}{
			{"pos.order.ready", uuid.New(), map[string]any{"order": uuid.New()}},
			{"directory.participation.stopped", suspended, map[string]any{"participationId": suspended, "status": "suspended", "reason": "x"}},
			{"directory.participation.stopped", rejected, map[string]any{"participationId": rejected, "status": "rejected", "reason": "x"}},
			{"notify.pos-notice", uuid.New(), map[string]any{"people": []uuid.UUID{a, b}, "title": "搬入", "body": "8時", "link": "https://pos.example.test/shops/x"}},
		} {
			if err := ob.Publish(ctx, e.topic, e.id, e.payload); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for range 2 { // 二度まわしても、同じ結果
		if _, err := srv.Dispatcher.DispatchBatch(ctx, 50); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(`SELECT count(*) FROM outbox_events WHERE topic LIKE 'pos.%' AND dispatched_at IS NOT NULL`); n != 0 {
		t.Errorf("KOS が POS のイベントを配信済みにした: %d", n)
	}
	if n := count(`SELECT count(*) FROM outbox_events WHERE topic NOT LIKE 'pos.%' AND dispatched_at IS NULL`); n != 0 {
		t.Errorf("KOS のイベントが残った: %d", n)
	}
	if n := count(`SELECT count(*) FROM outbox_events WHERE topic = 'pos.participation.suspended' AND payload->>'participationId' = $1`, suspended.String()); n != 1 {
		t.Errorf("停止の中継: %d", n)
	}
	if n := count(`SELECT count(*) FROM outbox_events WHERE topic = 'pos.participation.suspended'`); n != 1 {
		t.Errorf("不採択まで中継した: %d", n)
	}
	for _, p := range []uuid.UUID{a, b} {
		if n := count(`SELECT count(*) FROM inbox_item WHERE person_id = $1 AND source = 'pos' AND kind = 'notice' AND title = '搬入' AND link = 'https://pos.example.test/shops/x'`, p); n != 1 {
			t.Errorf("受信箱の件数: %d", n)
		}
	}
}

// TestPOSSessionInHR は、POS のセッションが KOS では使えないこと（21-FR-95）、KOS の口に POS の API がないこと（21-FR-90）、
// KOS で人を停止すると POS のセッションも失効すること（03-FR-03）を確かめる。
func TestPOSSessionInHR(t *testing.T) {
	srv, pool := goAuthServerSrv(t, false, nil)
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users (email, name, is_admin) VALUES ('admin@example.test', '管理者', true)`)
	exec(`INSERT INTO users (email, name, activated_at) VALUES ('member@example.test', '部員', now() - interval '1 hour')`)
	admin := newClient(t, ts)
	admin.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "admin@example.test"})
	member := newClient(t, ts)
	_, me := member.do("POST", "/api/v1/auth/dev-login", map[string]any{"email": "member@example.test"})

	tok := sessionFor(t, pool, me["id"].(string), "pos")
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/me", nil)
	req.AddCookie(&http.Cookie{Name: "hr_session", Value: tok})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("POS のセッションが KOS で通った: %d", res.StatusCode)
	}
	if res, _ := admin.do("GET", "/api/v1/pos/shops", nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("KOS の口の POS の API: %d（404 のはず）", res.StatusCode)
	}
	if res, p := admin.do("POST", "/api/v1/admin/people/"+me["id"].(string)+"/suspend", nil); res.StatusCode != http.StatusNoContent {
		t.Fatalf("停止: %d %v", res.StatusCode, p)
	}
	var live int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM session WHERE realm = 'pos' AND revoked_at IS NULL`).Scan(&live); err != nil || live != 0 {
		t.Fatalf("停止したのに POS のセッションが残った: %d %v", live, err)
	}
}
