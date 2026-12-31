package pg_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/directory/adapter/out/pg"
)

func TestSearchPeopleByNameAndEmail(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	a, b := uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES
		($1, 'a1@example.test', '山田 太郎', 'student'), ($2, 'b@example.test', '100%田中', 'teacher')`, a, b); err != nil {
		t.Fatal(err)
	}
	hits, err := s.SearchPeople(ctx, "山田", 10)
	if err != nil || len(hits) != 1 || hits[0].ID != a {
		t.Fatalf("名前: %+v %v", hits, err)
	}
	hits, _ = s.SearchPeople(ctx, "b@example", 10)
	if len(hits) != 1 || hits[0].ID != b {
		t.Fatalf("メール: %+v", hits)
	}
	// % は文字として扱う（全件に当たらない）
	hits, _ = s.SearchPeople(ctx, "%", 10)
	if len(hits) != 1 || hits[0].ID != b {
		t.Fatalf("%% の扱い: %+v", hits)
	}
}
