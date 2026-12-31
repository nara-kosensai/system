package pg_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/directory/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/directory/app"
)

// 二人の代表者が同時に抜けても、必ず一人は残る（10-FR-53）。
func TestRepresentativesLeavingTogetherKeepOne(t *testing.T) {
	pool := testdb.New(t, true)
	svc := &app.Service{Store: pg.NewStore(tx.NewRunner(pool)), Now: time.Now}
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	y, org := uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, y)
	exec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'class')`, org)
	people := [2]uuid.UUID{uuid.New(), uuid.New()}
	exec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'a@example.test', 'A', 'student'), ($2, 'b@example.test', 'B', 'student')`, people[0], people[1])
	p := uuid.New()
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', '店')`, p, org, y)
	for round := range 10 {
		exec(`DELETE FROM membership`)
		ids := [2]uuid.UUID{uuid.New(), uuid.New()}
		for i := range ids {
			exec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'representative')`, ids[i], p, people[i])
		}
		var wg sync.WaitGroup
		errs := [2]error{}
		for i := range ids {
			wg.Go(func() { errs[i] = svc.LeaveMembership(ctx, true, people[i], p, ids[i]) })
		}
		wg.Wait()
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM membership`).Scan(&n); err != nil || n != 1 {
			t.Fatalf("%d 回目: 残った代表者 = %d（%v %v）", round, n, errs, err)
		}
	}
}
