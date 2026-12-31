package pg_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	auditpg "github.com/fumikun/hr/libs/go/audit/adapter/out/pg"
	"github.com/fumikun/hr/libs/go/audit/app"
	"github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
)

// TestSearchPrefixAndActorName は、末尾が . の操作名で前方一致になること、操作者の表示名が出ることを確かめる。
func TestSearchPrefixAndActorName(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t, true)
	person := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, $2, '山田 花子', 'teacher')`,
		person, person.String()+"@example.test"); err != nil {
		t.Fatal(err)
	}
	r := auditpg.NewRecorder(tx.NewRunner(pool), clock.System{}, idgen.V7{})
	for _, action := range []string{"assign.run", "assign.move", "settings.scope"} {
		if err := r.Record(ctx, port.Event{ActorPersonID: person, Action: action, Changes: map[string]any{"n": 1}}); err != nil {
			t.Fatal(err)
		}
	}
	s := auditpg.NewQueryStore(tx.NewRunner(pool))
	evs, err := s.Search(ctx, app.Search{Since: time.Unix(0, 0), Action: "assign.", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 2 {
		t.Fatalf("前方一致の件数 = %d, want 2", len(evs))
	}
	for _, e := range evs {
		if e.ActorName != "山田 花子" {
			t.Errorf("操作者の表示名 = %q", e.ActorName)
		}
	}
	exact, err := s.Search(ctx, app.Search{Since: time.Unix(0, 0), Action: "assign.run", Limit: 10})
	if err != nil || len(exact) != 1 {
		t.Fatalf("完全一致 = %d件 err=%v", len(exact), err)
	}
}
