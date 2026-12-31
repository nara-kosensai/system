package app_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
	"github.com/fumikun/hr/services/accounts/internal/identity/port"
)

// 年度末の休眠（03-FR-72）: dryRun は何も変えず、本番は休眠にしてセッションを失効させ、1件の操作の記録を残す。
// KOS が送った今の一覧にない人が対象になる。
func TestDormancyRun(t *testing.T) {
	e := newEnv(t)
	e.user(t, "admin@example.test", true, true)
	admin := adminOf(t, e, "admin@example.test")
	s1 := insertPerson(t, e, "s1@example.test")
	s2 := insertPerson(t, e, "s2@example.test")
	// s1 はログインしている（有効化したあと）
	if _, err := e.pool.Exec(e.ctx, `UPDATE account SET activated_at = $2 WHERE id = $1`, s1, e.clk.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	l := e.dev(t, "s1@example.test")

	// 一覧がないうちは、何も決めない（dryRun でも本番でも）
	if _, err := e.svc.Dormancy(e.ctx, admin, 2027, true, e.m); !errors.Is(err, domain.ErrRetainedStale) {
		t.Fatalf("一覧がないのに dryRun: %v", err)
	}
	if _, err := e.svc.Dormancy(e.ctx, admin, 2027, false, e.m); !errors.Is(err, domain.ErrRetainedStale) {
		t.Fatalf("一覧がないのに本番: %v", err)
	}
	if n := countStatus(t, e, "active", s1, s2); n != 2 {
		t.Fatalf("一覧がないのに状態が変わった: %d", n)
	}

	// KOS が s2 を残すと言っている
	if err := e.svc.PutRetained(e.ctx, "system", e.clk.Now(), []uuid.UUID{s2}, e.m); err != nil {
		t.Fatal(err)
	}

	// dryRun は数えるだけ
	res, err := e.svc.Dormancy(e.ctx, admin, 2027, true, e.m)
	if err != nil {
		t.Fatal(err)
	}
	if res.Count != 1 || len(res.People) != 1 || res.People[0].PersonID != s1 {
		t.Fatalf("dryRun の対象: %+v", res)
	}
	if n := countStatus(t, e, "active", s1, s2); n != 2 {
		t.Fatalf("dryRun で状態が変わった: %d", n)
	}
	if p, _ := e.svc.Resolve(e.ctx, l.Token); p == nil {
		t.Fatal("dryRun でセッションが失効した")
	}
	var audits int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM audit_event WHERE action = 'identity.person.dormancy'`).Scan(&audits); err != nil || audits != 0 {
		t.Fatalf("dryRun で操作の記録が残った: %d %v", audits, err)
	}

	// 本番: s1 だけ休眠にして、セッションを失効させる。s2（一覧にいる）は残る
	res, err = e.svc.Dormancy(e.ctx, admin, 2027, false, e.m)
	if err != nil {
		t.Fatal(err)
	}
	if res.Count != 1 {
		t.Fatalf("休眠の数: %d", res.Count)
	}
	if n := countStatus(t, e, "dormant", s1); n != 1 {
		t.Fatalf("s1 が休眠になっていない: %d", n)
	}
	if n := countStatus(t, e, "active", s2); n != 1 {
		t.Fatalf("一覧の人が休眠になった")
	}
	if p, _ := e.svc.Resolve(e.ctx, l.Token); p != nil {
		t.Fatal("休眠の人のセッションが残っている")
	}
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM audit_event WHERE action = 'identity.person.dormancy'`).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("操作の記録は1件のはず: %d %v", audits, err)
	}

	// 休眠の人はログインできない。自動では戻らず、管理者の有効化で戻る
	if _, err := e.svc.DevLoginAs(e.ctx, "s1@example.test", e.m); err == nil {
		t.Fatal("休眠の人がログインできた")
	}
	if err := e.svc.Reactivate(e.ctx, admin, s1, e.m); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.DevLoginAs(e.ctx, "s1@example.test", e.m); err != nil {
		t.Fatalf("有効化の後のログイン: %v", err)
	}
}

// 一覧が48時間より古ければ、休眠は何も変えない（古い一覧で休眠にしない）。48時間以内なら行う。
func TestDormancyRefusesStaleList(t *testing.T) {
	e := newEnv(t)
	e.user(t, "admin@example.test", true, true)
	admin := adminOf(t, e, "admin@example.test")
	s1 := insertPerson(t, e, "s1@example.test")

	if err := e.svc.PutRetained(e.ctx, "system", e.clk.Now().Add(-49*time.Hour), []uuid.UUID{}, e.m); !errors.Is(err, domain.ErrRetainedInvalid) {
		t.Fatalf("空の一覧は受けない: %v", err)
	}
	if err := e.svc.PutRetained(e.ctx, "system", e.clk.Now().Add(-49*time.Hour), []uuid.UUID{uuid.New()}, e.m); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Dormancy(e.ctx, admin, 2027, true, e.m); !errors.Is(err, domain.ErrRetainedStale) {
		t.Fatalf("49時間の一覧の dryRun: %v", err)
	}
	if _, err := e.svc.Dormancy(e.ctx, admin, 2027, false, e.m); !errors.Is(err, domain.ErrRetainedStale) {
		t.Fatalf("49時間の一覧の本番: %v", err)
	}
	if n := countStatus(t, e, "active", s1); n != 1 {
		t.Fatalf("古い一覧で状態が変わった: %d", n)
	}

	// 47時間の一覧は使う（時計が進んでも、一覧の古さで決まる）
	if err := e.svc.PutRetained(e.ctx, "system", e.clk.Now().Add(-47*time.Hour), []uuid.UUID{uuid.New()}, e.m); err != nil {
		t.Fatal(err)
	}
	res, err := e.svc.Dormancy(e.ctx, admin, 2027, false, e.m)
	if err != nil {
		t.Fatal(err)
	}
	if res.Count != 1 || countStatus(t, e, "dormant", s1) != 1 {
		t.Fatalf("新しい一覧の休眠: %+v", res)
	}
}

// 一覧の置き換え: 全体で置き換える。古い時刻の一覧は、今の一覧を置き換えない。未来すぎる時刻は受けない。
func TestPutRetainedRules(t *testing.T) {
	e := newEnv(t)
	now := e.clk.Now()
	if err := e.svc.PutRetained(e.ctx, "system", now.Add(time.Hour), []uuid.UUID{uuid.New()}, e.m); !errors.Is(err, domain.ErrRetainedInvalid) {
		t.Fatalf("未来の一覧: %v", err)
	}
	if err := e.svc.PutRetained(e.ctx, "system", time.Time{}, []uuid.UUID{uuid.New()}, e.m); !errors.Is(err, domain.ErrRetainedInvalid) {
		t.Fatalf("時刻がない一覧: %v", err)
	}
	a, b := uuid.New(), uuid.New()
	if err := e.svc.PutRetained(e.ctx, "system", now.Add(-time.Hour), []uuid.UUID{a}, e.m); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.PutRetained(e.ctx, "system", now.Add(-2*time.Hour), []uuid.UUID{b}, e.m); !errors.Is(err, domain.ErrRetainedOlder) {
		t.Fatalf("古い一覧は置き換えない: %v", err)
	}
	// 同じ時刻の再送は置き換える。重複は1人として数える
	if err := e.svc.PutRetained(e.ctx, "system", now.Add(-time.Hour), []uuid.UUID{b, b}, e.m); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM retained_person`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("置き換えの件数: %d %v", n, err)
	}
	var has bool
	if err := e.pool.QueryRow(e.ctx, `SELECT EXISTS (SELECT 1 FROM retained_person WHERE person_id = $1)`, b).Scan(&has); err != nil || !has {
		t.Fatalf("新しい一覧の人がない: %v %v", has, err)
	}
}

// 管理者でなければ休眠を行えない。年度の値が決まりに合わなければ拒む。
func TestDormancyNeedsAdmin(t *testing.T) {
	e := newEnv(t)
	p := insertPerson(t, e, "member@example.test")
	if _, err := e.svc.Dormancy(e.ctx, &port.Principal{PersonID: p}, 2027, true, e.m); !errors.Is(err, domain.ErrNotAllowed) {
		t.Fatalf("管理者でない休眠: %v", err)
	}
	e.user(t, "root@example.test", true, true)
	admin := adminOf(t, e, "root@example.test")
	if _, err := e.svc.Dormancy(e.ctx, admin, 42, true, e.m); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("年度の値: %v", err)
	}
}

// countStatus は、渡した人のうち status の人の数
func countStatus(t *testing.T, e *env, status string, ids ...uuid.UUID) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM account WHERE status = $1 AND id = ANY($2::uuid[])`, status, ids).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
