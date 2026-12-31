package pg_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/db/migrations"
	"github.com/fumikun/hr/services/system/internal/accounting/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/accounting/app"
	"github.com/fumikun/hr/services/system/internal/accounting/domain"
)

const man = 10000

type fixture struct {
	svc      *app.Service
	fy       uuid.UUID
	planning uuid.UUID
	pr       uuid.UUID
	admin    app.Actor
	outsider app.Actor
	acct     app.Actor
}

func setup(t *testing.T) fixture {
	t.Helper()
	pool := testdb.NewWith(t, migrations.FS)
	ctx := context.Background()
	fy := uuid.New()
	person := uuid.New()
	acctPerson, outsider := uuid.New(), uuid.New()
	planning, pr := uuid.New(), uuid.New()
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 99, 'テスト')`, fy)
	mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'budget-test@example.invalid', '担当', 'student')`, person)
	mustExec(`INSERT INTO department (id, name) VALUES ($1, '企画部'), ($2, '広報部')`, planning, pr)
	mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'budget-acct@example.invalid', '会計', 'student'), ($2, 'budget-out@example.invalid', '外', 'student')`, acctPerson, outsider)
	mustExec(`INSERT INTO accounting_staff (fiscal_year_id, person_id) VALUES ($1, $2)`, fy, acctPerson)

	store := pg.NewStore(tx.NewRunner(pool))
	return fixture{
		svc:      &app.Service{Store: store},
		fy:       fy,
		planning: planning,
		pr:       pr,
		admin:    app.Actor{PersonID: person, IsAdmin: true},
		outsider: app.Actor{PersonID: outsider},
		acct:     app.Actor{PersonID: acctPerson},
	}
}

func TestBudgetFlowOnPostgres(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	sc := domain.SourceCommitteeFee
	ps, pr := f.planning.String(), f.pr.String()

	if err := f.svc.SetSourceTotal(ctx, f.admin, f.fy, sc, 180*man); err != nil {
		t.Fatalf("set total: %v", err)
	}
	if _, err := f.svc.Allocate(ctx, f.admin, f.fy, sc, ps, 55*man, "予算案"); err != nil {
		t.Fatalf("allocate: %v", err)
	}
	if _, err := f.svc.Allocate(ctx, f.admin, f.fy, sc, pr, 25*man, "予算案"); err != nil {
		t.Fatalf("allocate pr: %v", err)
	}
	// 配当済みを下回る総額は決められない
	if err := f.svc.SetSourceTotal(ctx, f.admin, f.fy, sc, 70*man); !errors.Is(err, domain.ErrInsufficient) {
		t.Fatalf("lower total: %v", err)
	}
	// 融通（同じ財源の中）
	tr, err := f.svc.Transfer(ctx, f.admin, f.fy, sc, ps, pr, 10*man, "展示")
	if err != nil {
		t.Fatalf("transfer: %v", err)
	}
	view, err := f.svc.Budget(ctx, f.admin, f.fy)
	if err != nil {
		t.Fatalf("budget: %v", err)
	}
	l := view.Ledger
	if got := l.Balance(sc, ps); got != 45*man {
		t.Errorf("planning = %d, want 450000", got)
	}
	if got := l.Balance(sc, pr); got != 35*man {
		t.Errorf("pr = %d, want 350000", got)
	}
	// 残りを超える支出は確定できない。確定した支出は残りを減らす
	if _, err := f.svc.ConfirmSpend(ctx, f.admin, f.fy, domain.Spend{Source: sc, Dept: pr, Amount: 36 * man}); !errors.Is(err, domain.ErrInsufficient) {
		t.Fatalf("over spend: %v", err)
	}
	if _, err := f.svc.ConfirmSpend(ctx, f.admin, f.fy, domain.Spend{Source: sc, Dept: pr, Amount: 5 * man}); err != nil {
		t.Fatalf("spend: %v", err)
	}
	// 取り消しは逆向きの融通。元の動きは残る
	if _, err := f.svc.Reverse(ctx, f.admin, f.fy, tr.ID); err != nil {
		t.Fatalf("reverse: %v", err)
	}
	view, _ = f.svc.Budget(ctx, f.admin, f.fy)
	l = view.Ledger
	if got := l.Balance(sc, ps); got != 55*man {
		t.Errorf("planning after reverse = %d, want 550000", got)
	}
	if got := l.Balance(sc, pr); got != 20*man {
		t.Errorf("pr after reverse and spend = %d, want 200000", got)
	}
	if n := len(l.Movements); n != 4 {
		t.Errorf("movements = %d, want 4 (2 allocations, transfer, reversal)", n)
	}
}

func TestOnlyBudgetManagersCanMove(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if _, err := f.svc.Allocate(ctx, f.outsider, f.fy, domain.SourceSponsorAid, f.pr.String(), 1, ""); !errors.Is(err, app.ErrForbidden) {
		t.Fatalf("outsider allocate: %v", err)
	}
}

func TestReverseRejectsAllocation(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	sc := domain.SourceCommitteeFee
	if err := f.svc.SetSourceTotal(ctx, f.admin, f.fy, sc, 10*man); err != nil {
		t.Fatal(err)
	}
	row, err := f.svc.Allocate(ctx, f.admin, f.fy, sc, f.pr.String(), 1*man, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Reverse(ctx, f.admin, f.fy, row.ID); !errors.Is(err, app.ErrNotTransfer) {
		t.Fatalf("reverse allocation: %v", err)
	}
}
