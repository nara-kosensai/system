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

// 受信箱の並び（12-FR-04）: 期限切れが上、期限の近い順、期限なしは後。完了したやることは出さない（12-FR-01）。
func TestInboxOrderAndDone(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	svc := &app.Service{Store: s, Now: time.Now}
	ctx := context.Background()
	person := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'p@example.test', 'p', 'student')`, person); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	soon, overdue := now.Add(24*time.Hour), now.Add(-time.Hour)
	add := func(title string, due *time.Time) uuid.UUID {
		id, err := svc.Add(ctx, app.NewItem{PersonID: person, Kind: "todo", Title: title, DueAt: due, Source: "documents"})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	noDue := add("期限なし", nil)
	_ = add("明日まで", &soon)
	_ = add("期限切れ", &overdue)
	done := add("完了済み", &soon)
	if err := svc.Complete(ctx, done); err != nil {
		t.Fatal(err)
	}
	got, err := svc.List(ctx, person, app.Filter{})
	if err != nil || len(got) != 3 {
		t.Fatalf("一覧（完了は出さない）: %d %v", len(got), err)
	}
	if got[0].Title != "期限切れ" || got[1].Title != "明日まで" || got[2].ID != noDue {
		t.Fatalf("並び: %s, %s, %s", got[0].Title, got[1].Title, got[2].Title)
	}
	if c, _ := svc.Count(ctx, person); c.OpenTodos != 3 || c.Unread != 3 {
		t.Fatalf("数: %+v", c)
	}
}
