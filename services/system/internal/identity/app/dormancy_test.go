package app_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/identity/domain"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

// 年度末の休眠（03-FR-72）の数え方: dryRun は何も変えず、対象の人を数えて先頭を返す。
// 休眠にするのは Kosensai ID（accounts）なので、KOS で本番を行う要求は拒む（KOS の状態だけが変わるのを防ぐ）。
func TestDormancyRun(t *testing.T) {
	e := newEnv(t)
	e.user(t, "admin@example.test", true, true)
	admin := adminOf(t, e, "admin@example.test")
	next := uuid.New()
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO fiscal_year (id, number, name, status) VALUES ($1, 2, '次', 'prep')`, next); err != nil {
		t.Fatal(err)
	}
	s1 := insertPerson(t, e, "s1@example.test")
	s2 := insertPerson(t, e, "s2@example.test")
	// s1 はログインしている（有効化したあと）
	if _, err := e.pool.Exec(e.ctx, `UPDATE person SET activated_at = $2 WHERE id = $1`, s1, e.clk.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	l := e.dev(t, "s1@example.test")

	// dryRun は数えるだけ
	res, err := e.svc.Dormancy(e.ctx, admin, next, true, e.m)
	if err != nil {
		t.Fatal(err)
	}
	if res.Count != 2 || len(res.People) != 2 {
		t.Fatalf("dryRun の対象: %d %d", res.Count, len(res.People))
	}
	var n int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM person WHERE status = 'active' AND id IN ($1, $2)`, s1, s2).Scan(&n); err != nil || n != 2 {
		t.Fatalf("dryRun で状態が変わった: %d %v", n, err)
	}
	if p, _ := e.svc.Resolve(e.ctx, l.Token); p == nil {
		t.Fatal("dryRun でセッションが失効した")
	}

	// 本番は KOS では拒む。何も変えず、操作の記録も残さない
	if _, err := e.svc.Dormancy(e.ctx, admin, next, false, e.m); !errors.Is(err, domain.ErrDormancyByAccounts) {
		t.Fatalf("KOS の本番の休眠: %v", err)
	}
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM person WHERE status = 'active' AND id IN ($1, $2)`, s1, s2).Scan(&n); err != nil || n != 2 {
		t.Fatalf("拒んだのに状態が変わった: %d %v", n, err)
	}
	if p, _ := e.svc.Resolve(e.ctx, l.Token); p == nil {
		t.Fatal("拒んだのにセッションが失効した")
	}
	var audits int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM audit_event WHERE action = 'identity.person.dormancy'`).Scan(&audits); err != nil || audits != 0 {
		t.Fatalf("操作の記録が残った: %d %v", audits, err)
	}
}

// 管理者でなければ休眠を数えられない。
func TestDormancyNeedsAdmin(t *testing.T) {
	e := newEnv(t)
	p := insertPerson(t, e, "member@example.test")
	if _, err := e.svc.Dormancy(e.ctx, &port.Principal{PersonID: p}, uuid.New(), true, e.m); !errors.Is(err, domain.ErrNotAllowed) {
		t.Fatalf("管理者でない休眠: %v", err)
	}
}
