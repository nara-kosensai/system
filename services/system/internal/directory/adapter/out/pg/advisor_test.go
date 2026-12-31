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
	"github.com/fumikun/hr/services/system/internal/directory/app"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// 担当の DB の確かめ: 同じ年度の二つの参加に一人を入れられる（一意制約は外れている）。
// 例外は有効なものを一つだけ書け、取り消すと記録は残る。理由は空を入れられない。
func TestAdvisorStoreAndExceptions(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	year, org, p1, p2, teacher, admin := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, year)
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'class')`, org)
	mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'advisor-teacher@example.invalid', '教員', 'teacher')`, teacher)
	mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'advisor-admin@example.invalid', '管理者', 'external')`, admin)
	org2 := uuid.New()
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体2', 'class')`, org2)
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', '店')`, p1, org, year)
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', '店2')`, p2, org2, year)

	// 同じ年度の二つの参加に、同じ教員を入れられる
	if err := s.SetAdvisors(ctx, p1, year, []uuid.UUID{teacher}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAdvisors(ctx, p2, year, []uuid.UUID{teacher}); err != nil {
		t.Fatalf("一意制約が残っている: %v", err)
	}
	if ok, err := s.AdvisesOther(ctx, teacher, year, p1); err != nil || !ok {
		t.Fatalf("ほかの参加の担当を見つけられない: %v %v", ok, err)
	}
	if err := s.SetAdvisors(ctx, p2, year, nil); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.AdvisesOther(ctx, teacher, year, p1); err != nil || ok {
		t.Fatalf("外したあとも担当と見る: %v %v", ok, err)
	}

	// 例外は有効なものを一つだけ
	if err := s.LockAdvisorYear(ctx, year); err != nil {
		t.Fatal(err)
	}
	e := app.PersonRuleException{ID: uuid.New(), FiscalYearID: year, Rule: app.RuleAdvisorUnique, PersonID: teacher,
		Reason: "二つの団体の顧問", GrantedBy: admin, GrantedAt: now}
	if err := s.GrantPersonException(ctx, e); err != nil {
		t.Fatal(err)
	}
	e2 := e
	e2.ID = uuid.New()
	if err := s.GrantPersonException(ctx, e2); !errors.Is(err, app.ErrExceptionExists) {
		t.Fatalf("有効な例外の二重: %v", err)
	}
	if ok, err := s.ActivePersonException(ctx, year, app.RuleAdvisorUnique, teacher); err != nil || !ok {
		t.Fatalf("有効な例外が見えない: %v %v", ok, err)
	}
	empty := e
	empty.ID, empty.Reason = uuid.New(), "   "
	if err := s.GrantPersonException(ctx, empty); err == nil {
		t.Fatal("空の理由が入った")
	}

	at := now.Add(time.Hour)
	got, err := s.RevokePersonException(ctx, e.ID, at)
	if err != nil || got.RevokedAt == nil || !got.RevokedAt.Equal(at) {
		t.Fatalf("取り消し: %+v %v", got, err)
	}
	if _, err := s.RevokePersonException(ctx, e.ID, at); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("取り消し済みをもう一度: %v", err)
	}
	if ok, err := s.ActivePersonException(ctx, year, app.RuleAdvisorUnique, teacher); err != nil || ok {
		t.Fatalf("取り消したのに有効: %v %v", ok, err)
	}
	list, err := s.PersonExceptions(ctx, year)
	if err != nil || len(list) != 1 || list[0].RevokedAt == nil || list[0].Reason != "二つの団体の顧問" {
		t.Fatalf("一覧: %+v %v", list, err)
	}
	if list[0].DisplayName != "教員" {
		t.Fatalf("一覧の名前が入らない: %+v", list[0])
	}
}
