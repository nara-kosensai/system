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

// 消去の予告（19-FR-62）: 期限の30日前（期限の日が今日から29日後）に、管理者へ一度だけ知らせる。dry-run は書かない。
func TestRetentionNoticeOncePerAdmin(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	jst := time.FixedZone("JST", 9*3600)
	now := time.Date(2027, 1, 10, 8, 0, 0, 0, jst)
	admin, staffer, fy := uuid.New(), uuid.New(), uuid.New()
	_, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation, is_admin) VALUES
($1, 'admin@example.test', '管理者', 'teacher', true), ($2, 'staff@example.test', 'スタッフ', 'student', false)`, admin, staffer)
	must(err)
	// 期限の日は now+29 日（2027-02-08）。消去は翌日（2027-02-09）から。
	_, err = pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name, retain_until) VALUES ($1, 1, '第1回', '2027-02-08')`, fy)
	must(err)

	inbox := &app.Service{Store: pg.NewStore(tx.NewRunner(pool)), Now: func() time.Time { return now }}
	n := &app.RetentionNotices{Store: pg.NewRetentionNoticeStore(tx.NewRunner(pool)), Inbox: inbox, Now: func() time.Time { return now }}

	got, err := n.Notify(ctx, now, true)
	must(err)
	if got != 1 {
		t.Fatalf("dry-run count = %d, want 1 (one admin)", got)
	}
	var cnt int
	must(pool.QueryRow(ctx, `SELECT count(*) FROM retention_notice_sent`).Scan(&cnt))
	if cnt != 0 {
		t.Fatalf("dry-run wrote %d notices", cnt)
	}

	got, err = n.Notify(ctx, now, false)
	must(err)
	if got != 1 {
		t.Fatalf("first run count = %d, want 1", got)
	}
	got, err = n.Notify(ctx, now, false)
	must(err)
	if got != 0 {
		t.Fatalf("second run count = %d, want 0 (already sent)", got)
	}
	must(pool.QueryRow(ctx, `SELECT count(*) FROM inbox_item WHERE person_id = $1`, admin).Scan(&cnt))
	if cnt != 1 {
		t.Fatalf("admin inbox items = %d, want 1", cnt)
	}
	must(pool.QueryRow(ctx, `SELECT count(*) FROM inbox_item WHERE person_id = $1`, staffer).Scan(&cnt))
	if cnt != 0 {
		t.Fatalf("staff inbox items = %d, want 0", cnt)
	}
}
