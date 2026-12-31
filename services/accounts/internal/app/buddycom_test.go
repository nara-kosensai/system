package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/accounts/db/migrations"
	bcpg "github.com/fumikun/hr/services/accounts/internal/buddycom/adapter/out/pg"
	bcapp "github.com/fumikun/hr/services/accounts/internal/buddycom/app"
	bcdomain "github.com/fumikun/hr/services/accounts/internal/buddycom/domain"
)

// bcFixture は、人1人と、その人の利用の許可を置く Buddycom の写し（DB）。
type bcFixture struct {
	ctx    context.Context
	pool   *pgxpool.Pool
	now    time.Time
	bc     *bcapp.Service
	person uuid.UUID
	gate   samlBuddycom
}

func newBCFixture(t *testing.T) *bcFixture {
	t.Helper()
	pool := testdb.NewWith(t, migrations.FS)
	r := tx.NewRunner(pool)
	now := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	bc := &bcapp.Service{Store: bcpg.NewStore(r), Clock: clock.NewFake(now)}
	f := &bcFixture{ctx: context.Background(), pool: pool, now: now, bc: bc, person: uuid.New(), gate: samlBuddycom{BC: bc}}
	if _, err := pool.Exec(f.ctx, `INSERT INTO account (id, email, display_name, status) VALUES ($1, 'student@example.test', '山田 太郎', 'active')`, f.person); err != nil {
		t.Fatal(err)
	}
	return f
}

// ent は、テストの既定の割り当て（承認済み・有効・配布期間の制限なし）。
func (f *bcFixture) ent(mut func(*bcdomain.Entitlement)) bcdomain.Entitlement {
	e := bcdomain.Entitlement{ID: uuid.NewString(), PersonID: f.person.String(), LoginID: "11401", Kind: bcdomain.KindPersonal,
		DisplayName: "山田 太郎", ValidFrom: f.now.Add(-time.Hour), Approved: true}
	if mut != nil {
		mut(&e)
	}
	return e
}

// TestBuddycomApprovalGate は、SAML の判定が Kosensai ID の写しだけで決まること（08-FR-20・26）を、状態ごとに確かめる。
func TestBuddycomApprovalGate(t *testing.T) {
	f := newBCFixture(t)
	past, future := f.now.Add(-time.Minute), f.now.Add(time.Hour)
	cases := []struct {
		name       string
		items      []bcdomain.Entitlement
		wantUsable int
		wantUnappr bool
		wantClosed bool
	}{
		{"no-identity（割り当てがない）", nil, 0, false, false},
		{"not-approved（KOS が承認していない）", []bcdomain.Entitlement{f.ent(func(e *bcdomain.Entitlement) { e.Approved = false })}, 0, true, false},
		{"approved（発行できる）", []bcdomain.Entitlement{f.ent(nil)}, 1, false, false},
		{"period-closed（配布期間の前）", []bcdomain.Entitlement{f.ent(func(e *bcdomain.Entitlement) { e.DistributionFrom = &future })}, 0, false, true},
		{"period-closed（配布期間の後）", []bcdomain.Entitlement{f.ent(func(e *bcdomain.Entitlement) { e.DistributionUntil = &past })}, 0, false, true},
		{"revoked（取り消し）", []bcdomain.Entitlement{f.ent(func(e *bcdomain.Entitlement) { e.Revoked = true })}, 0, false, false},
		{"expired（有効期間の後）", []bcdomain.Entitlement{f.ent(func(e *bcdomain.Entitlement) { e.ValidUntil = &past })}, 0, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := f.bc.Replace(f.ctx, f.person, c.items); err != nil {
				t.Fatal(err)
			}
			ids, err := f.gate.UsableIdentities(f.ctx, f.person, f.now)
			if err != nil {
				t.Fatal(err)
			}
			if len(ids) != c.wantUsable {
				t.Fatalf("usable = %d, want %d", len(ids), c.wantUsable)
			}
			unappr, err := f.gate.HasUnapproved(f.ctx, f.person, f.now)
			if err != nil || unappr != c.wantUnappr {
				t.Fatalf("unapproved = %v (%v), want %v", unappr, err, c.wantUnappr)
			}
			closed, err := f.gate.Closed(f.ctx, f.person, f.now)
			if err != nil || closed != c.wantClosed {
				t.Fatalf("closed = %v (%v), want %v", closed, err, c.wantClosed)
			}
		})
	}
}

// TestBuddycomSyncReplacesWholeSet は、同期が人の許可の全体を置き換えること（送られなかったものは消える）と、
// 規則に反する項目があれば何も変えないこと（一括の失敗）を確かめる。
func TestBuddycomSyncReplacesWholeSet(t *testing.T) {
	f := newBCFixture(t)
	a := f.ent(nil)
	b := f.ent(func(e *bcdomain.Entitlement) {
		e.LoginID = "kosensai1"
		e.Kind = bcdomain.KindShared
		e.DepartmentName = "情報部"
	})
	if err := f.bc.Replace(f.ctx, f.person, []bcdomain.Entitlement{a, b}); err != nil {
		t.Fatal(err)
	}
	if err := f.bc.Replace(f.ctx, f.person, []bcdomain.Entitlement{b}); err != nil {
		t.Fatal(err)
	}
	got, err := f.bc.List(f.ctx, f.person)
	if err != nil || len(got) != 1 || got[0].ID != b.ID || got[0].DepartmentName != "情報部" {
		t.Fatalf("after replace: %+v %v", got, err)
	}
	// 規則に反する項目（@ を含む ID）が1つでもあれば、何も変えない
	bad := f.ent(func(e *bcdomain.Entitlement) { e.LoginID = "x@y" })
	if err := f.bc.Replace(f.ctx, f.person, []bcdomain.Entitlement{a, bad}); !errors.Is(err, bcdomain.ErrInvalid) {
		t.Fatalf("invalid item: %v", err)
	}
	if got, _ := f.bc.List(f.ctx, f.person); len(got) != 1 {
		t.Fatalf("changed by a rejected batch: %d", len(got))
	}
	// 別の人の割り当てと同じ id は受けない（割り当てを人から人へ移さない）
	other := uuid.New()
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO account (id, email, display_name, status) VALUES ($1, 'other@example.test', '佐藤 花子', 'active')`, other); err != nil {
		t.Fatal(err)
	}
	stolen := b
	stolen.PersonID = other.String()
	if err := f.bc.Replace(f.ctx, other, []bcdomain.Entitlement{stolen}); !errors.Is(err, bcdomain.ErrIDConflict) {
		t.Fatalf("id of another person: %v", err)
	}
	if got, _ := f.bc.List(f.ctx, f.person); len(got) != 1 || got[0].ID != b.ID {
		t.Fatalf("the first person's entitlement changed: %+v", got)
	}
	// 人がいなければ ErrPersonNotFound
	missing := f.ent(func(e *bcdomain.Entitlement) { e.PersonID = uuid.NewString() })
	if err := f.bc.Replace(f.ctx, uuid.MustParse(missing.PersonID), []bcdomain.Entitlement{missing}); !errors.Is(err, bcapp.ErrPersonNotFound) {
		t.Fatalf("unknown person: %v", err)
	}
	// 削除は全部消す
	if err := f.bc.Delete(f.ctx, f.person); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.bc.List(f.ctx, f.person); len(got) != 0 {
		t.Fatalf("after delete: %d", len(got))
	}
}

// TestBuddycomLoginLogAndTenant は、ログインの記録（発行・拒否）と、テナントの設定を確かめる。
func TestBuddycomLoginLogAndTenant(t *testing.T) {
	f := newBCFixture(t)
	if _, err := f.bc.TenantDomain(f.ctx); !errors.Is(err, bcapp.ErrTenantNotSet) {
		t.Fatalf("tenant before set: %v", err)
	}
	if err := f.bc.SetTenant(f.ctx, "buddycom.example.test"); err != nil {
		t.Fatal(err)
	}
	if d, err := f.bc.TenantDomain(f.ctx); err != nil || d != "buddycom.example.test" {
		t.Fatalf("tenant = %q %v", d, err)
	}
	if err := f.bc.RecordLogin(f.ctx, bcapp.LoginRecord{PersonID: f.person, Result: "denied", Reason: "no-identity"}); err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	if err := f.bc.RecordLogin(f.ctx, bcapp.LoginRecord{EntitlementID: &id, PersonID: f.person, Result: "issued"}); err != nil {
		t.Fatal(err)
	}
	logs, err := f.bc.Logins(f.ctx, f.person, 10)
	if err != nil || len(logs) != 2 {
		t.Fatalf("logins = %d %v", len(logs), err)
	}
}
