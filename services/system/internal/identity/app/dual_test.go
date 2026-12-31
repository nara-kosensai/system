package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/identity/app"
	"github.com/fumikun/hr/services/system/internal/identity/domain"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

// insertPerson は、旧 users に結び付かない人を直接作る（統合の対象）。
func insertPerson(t *testing.T, e *env, email string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, $2, $3, 'external')`, id, email, "人"); err != nil {
		t.Fatal(err)
	}
	return id
}

func principal(id uuid.UUID) *port.Principal {
	return &port.Principal{PersonID: id, IsAdmin: true}
}

// 人の統合は、管理者一人で終わる（10-FR-13）。承認済みの記録が残る。資格情報は accounts が持つので、KOS では人だけを統合する。
func TestPersonMergeBySingleAdmin(t *testing.T) {
	e := newEnv(t)
	a1 := insertPerson(t, e, "a1@example.test")
	keep := insertPerson(t, e, "keep@example.test")
	drop := insertPerson(t, e, "drop@example.test")

	d, err := e.svc.MergePerson(e.ctx, principal(a1), keep, drop, e.m)
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != domain.DualApproved || d.RequestedBy != a1 || d.ApprovedBy == nil || *d.ApprovedBy != a1 {
		t.Fatalf("統合の記録: %+v", d)
	}
	if _, err := e.svc.Store.PersonByID(e.ctx, drop); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("消す人が残っている: %v", err)
	}
	if err := e.svc.ApproveDual(e.ctx, principal(a1), d.ID, e.m); !errors.Is(err, domain.ErrDualDecided) {
		t.Fatalf("二度目の承認: %v", err)
	}
}

// 二者承認をやめる前に作られた申請は、申請した人も承認できる。
func TestPendingPersonMergeApprovedByRequester(t *testing.T) {
	e := newEnv(t)
	a1 := insertPerson(t, e, "a1@example.test")
	keep := insertPerson(t, e, "keep@example.test")
	drop := insertPerson(t, e, "drop@example.test")
	d := app.DualRequest{ID: uuid.New(), Action: domain.ActionPersonMerge, Keep: keep, Drop: drop,
		Status: domain.DualPending, RequestedBy: a1, RequestedAt: e.clk.Now()}
	if err := e.svc.Store.InsertDual(e.ctx, &d); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.ApproveDual(e.ctx, principal(drop), d.ID, e.m); !errors.Is(err, domain.ErrSelf) {
		t.Fatalf("消される本人の承認: %v", err)
	}
	if err := e.svc.ApproveDual(e.ctx, principal(a1), d.ID, e.m); err != nil {
		t.Fatalf("申請した人の承認: %v", err)
	}
	if _, err := e.svc.Store.PersonByID(e.ctx, drop); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("消す人が残っている: %v", err)
	}
}

// noDual は、失敗した統合の申請の記録が残っていないことを確かめる。
func noDual(t *testing.T, e *env) {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM dual_control_request`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("失敗した統合の記録が残っている: %d %v", n, err)
	}
}

// 旧 users に結び付いた人は統合しない。何も変えず、記録も残さない。
func TestPersonMergeRefusesLegacyLinked(t *testing.T) {
	e := newEnv(t)
	a1 := insertPerson(t, e, "a1@example.test")
	keep := insertPerson(t, e, "keep@example.test")
	e.user(t, "old@example.test", false, true)
	var old uuid.UUID
	if err := e.pool.QueryRow(e.ctx, `SELECT id FROM person WHERE email = 'old@example.test'`).Scan(&old); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.MergePerson(e.ctx, principal(a1), keep, old, e.m); !errors.Is(err, domain.ErrMergeLegacy) {
		t.Fatalf("旧 users の人: %v", err)
	}
	if _, err := e.svc.Store.PersonByID(e.ctx, old); err != nil {
		t.Fatalf("消す人が消えた: %v", err)
	}
	noDual(t, e)
}

// 一意の値がぶつかる統合は、何も変えずに失敗する（両方に同じ種類の行がある）。
func TestPersonMergeConflictChangesNothing(t *testing.T) {
	e := newEnv(t)
	a1 := insertPerson(t, e, "a1@example.test")
	keep := insertPerson(t, e, "keep@example.test")
	drop := insertPerson(t, e, "drop@example.test")
	for _, p := range []uuid.UUID{keep, drop} {
		if _, err := e.pool.Exec(e.ctx, `INSERT INTO inbox_channel_pref (person_id, channel, enabled) VALUES ($1, 'email', true)`, p); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.svc.MergePerson(e.ctx, principal(a1), keep, drop, e.m); !errors.Is(err, domain.ErrMergeConflict) {
		t.Fatalf("ぶつかる統合: %v", err)
	}
	if _, err := e.svc.Store.PersonByID(e.ctx, drop); err != nil {
		t.Fatalf("失敗したのに消す人が消えた: %v", err)
	}
	var n int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM inbox_channel_pref WHERE person_id = $1`, drop).Scan(&n); err != nil || n != 1 {
		t.Fatalf("失敗したのに行が動いた: %d %v", n, err)
	}
	noDual(t, e)
}

// 管理者でなければ統合できない。同じ人どうしは統合できず、操作している本人は消せない。
func TestPersonMergeGuards(t *testing.T) {
	e := newEnv(t)
	a1 := insertPerson(t, e, "a1@example.test")
	keep := insertPerson(t, e, "keep@example.test")
	drop := insertPerson(t, e, "drop@example.test")
	member := &port.Principal{PersonID: keep}
	if _, err := e.svc.MergePerson(e.ctx, member, keep, drop, e.m); !errors.Is(err, domain.ErrNotAllowed) {
		t.Fatalf("管理者でない統合: %v", err)
	}
	if _, err := e.svc.MergePerson(e.ctx, principal(a1), keep, keep, e.m); !errors.Is(err, domain.ErrMergeSame) {
		t.Fatalf("同じ人: %v", err)
	}
	if _, err := e.svc.MergePerson(e.ctx, principal(a1), keep, a1, e.m); !errors.Is(err, domain.ErrSelf) {
		t.Fatalf("本人を消す: %v", err)
	}
}

// fakePerformer は、ほかのモジュールの二者承認の操作（登録の口）を試験で置き換える。
type fakePerformer struct {
	calls int
	fail  error
	data  []byte
}

func (p *fakePerformer) Perform(_ context.Context, _ *port.Principal, d app.DualRequest, _ uuid.UUID, _ app.Meta) error {
	p.calls++
	p.data = d.Data
	return p.fail
}

// ほかのモジュールの二者承認（RequestAction）も、申請した人は承認できず、別の管理者が承認すると操作が行われる。
// 操作が失敗したら、承認も取り消す。
func TestRequestActionNeedsSecondAdminAndRollsBack(t *testing.T) {
	e := newEnv(t)
	a1 := insertPerson(t, e, "a1@example.test")
	a2 := insertPerson(t, e, "a2@example.test")
	p := &fakePerformer{}
	e.svc.RegisterDual("test.action", p)

	if _, err := e.svc.RequestAction(e.ctx, principal(a1), "unknown.action", "", nil, e.m); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unregistered action: %v", err)
	}
	d, err := e.svc.RequestAction(e.ctx, principal(a1), "test.action", "理由", []byte(`{"x":1}`), e.m)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.ApproveDual(e.ctx, principal(a1), d.ID, e.m); !errors.Is(err, domain.ErrSelf) {
		t.Fatalf("self approval: %v", err)
	}
	if p.calls != 0 {
		t.Fatal("the action ran before a second admin approved")
	}
	// 操作が失敗したら、承認も残らない
	p.fail = errors.New("boom")
	if err := e.svc.ApproveDual(e.ctx, principal(a2), d.ID, e.m); err == nil {
		t.Fatal("failing action approved")
	}
	var status string
	if err := e.pool.QueryRow(e.ctx, `SELECT status FROM dual_control_request WHERE id = $1`, d.ID).Scan(&status); err != nil || status != "pending" {
		t.Fatalf("status after failed action = %q %v", status, err)
	}
	p.fail = nil
	if err := e.svc.ApproveDual(e.ctx, principal(a2), d.ID, e.m); err != nil {
		t.Fatal(err)
	}
	if p.calls != 2 || string(p.data) != `{"x": 1}` {
		t.Fatalf("calls=%d data=%s", p.calls, p.data)
	}
	if err := e.svc.ApproveDual(e.ctx, principal(a2), d.ID, e.m); !errors.Is(err, domain.ErrDualDecided) {
		t.Fatalf("second approval: %v", err)
	}
}
