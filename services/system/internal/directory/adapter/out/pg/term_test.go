package pg_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/directory/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

func TestPersonTermPerYear(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	person, y1, y2 := uuid.New(), uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回'), ($2, 2, '第2回')`, y1, y2); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 't@example.test', '人', 'student')`, person); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := s.SavePersonTerm(ctx, person, y1, domain.Term{Grade: 2, ClassName: "A", Department: "電気"}, now); err != nil {
		t.Fatal(err)
	}
	// 翌年は進級して、年度ごとに別の値（10-FR-11）
	if err := s.SavePersonTerm(ctx, person, y2, domain.Term{Grade: 3, ClassName: "B"}, now); err != nil {
		t.Fatal(err)
	}
	got, err := s.PersonTerm(ctx, person, y1)
	if err != nil || got.Grade != 2 || got.ClassName != "A" || got.Department != "電気" {
		t.Fatalf("第1回: %+v %v", got, err)
	}
	// 上書き
	if err := s.SavePersonTerm(ctx, person, y1, domain.Term{Grade: 4}, now); err != nil {
		t.Fatal(err)
	}
	got, _ = s.PersonTerm(ctx, person, y1)
	if got.Grade != 4 || got.ClassName != "" {
		t.Fatalf("上書き後: %+v", got)
	}
	if _, err := s.PersonTerm(ctx, person, uuid.New()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("ない年度: %v", err)
	}
}
