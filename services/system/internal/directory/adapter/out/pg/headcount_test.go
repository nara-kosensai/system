package pg_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/directory/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

func TestHeadcountRuleRoundTrip(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	year := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, year); err != nil {
		t.Fatal(err)
	}
	rules := []domain.HeadcountRule{{Role: domain.RoleCook, Min: 4, Max: 6}, {Role: domain.RoleSeller, Min: 3}}
	if err := s.SaveHeadcountRules(ctx, year, domain.KindShop, rules); err != nil {
		t.Fatal(err)
	}
	got, err := s.HeadcountRules(ctx, year, domain.KindShop)
	if err != nil || len(got) != 2 {
		t.Fatalf("読めない: %+v %v", got, err)
	}
	// 上限なし（Max=0）は NULL で保存され、0 で戻る
	var seller domain.HeadcountRule
	for _, r := range got {
		if r.Role == domain.RoleSeller {
			seller = r
		}
	}
	if seller.Min != 3 || seller.Max != 0 {
		t.Fatalf("販売: %+v", seller)
	}
	// 置き換え（空なら残らない）
	if err := s.SaveHeadcountRules(ctx, year, domain.KindShop, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.HeadcountRules(ctx, year, domain.KindShop); len(got) != 0 {
		t.Fatalf("消えていない: %+v", got)
	}
}
