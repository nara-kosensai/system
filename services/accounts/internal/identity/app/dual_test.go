package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/identity/app"
	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
	"github.com/fumikun/hr/services/accounts/internal/identity/port"
)

// insertPerson はテスト用の人を直接作る。
func insertPerson(t *testing.T, e *env, email string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO account (id, email, display_name) VALUES ($1, $2, $3)`, id, email, "人"); err != nil {
		t.Fatal(err)
	}
	return id
}

func principal(id uuid.UUID) *port.Principal {
	return &port.Principal{PersonID: id, IsAdmin: true}
}

// 人の統合は、申請と別の管理者が承認して行う（10-FR-13・03-FR-65）。消す人の資格情報は残す人に付け替わる。
// 管理者でなければ申請も承認もできない。同じ人どうしは統合できない。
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

// 管理者でない人は、二者承認の申請の一覧も、承認も、却下もできない（サーバーの権限チェック）。
func TestNonAdminCannotListOrDecideDual(t *testing.T) {
	e := newEnv(t)
	a1 := insertPerson(t, e, "a1@example.test")
	member := insertPerson(t, e, "member@example.test")
	p := &fakePerformer{}
	e.svc.RegisterDual("test.action", p)
	d, err := e.svc.RequestAction(e.ctx, principal(a1), "test.action", "理由", []byte(`{}`), e.m)
	if err != nil {
		t.Fatal(err)
	}
	notAdmin := &port.Principal{PersonID: member, IsAdmin: false}
	if _, err := e.svc.ListPendingDual(e.ctx, notAdmin); !errors.Is(err, domain.ErrNotAllowed) {
		t.Fatalf("list by non-admin: %v", err)
	}
	if err := e.svc.ApproveDual(e.ctx, notAdmin, d.ID, e.m); !errors.Is(err, domain.ErrNotAllowed) {
		t.Fatalf("approve by non-admin: %v", err)
	}
	if err := e.svc.RejectDual(e.ctx, notAdmin, d.ID, e.m); !errors.Is(err, domain.ErrNotAllowed) {
		t.Fatalf("reject by non-admin: %v", err)
	}
	if p.calls != 0 {
		t.Fatal("the action ran for a non-admin")
	}
	var status string
	if err := e.pool.QueryRow(e.ctx, `SELECT status FROM dual_control_request WHERE id = $1`, d.ID).Scan(&status); err != nil || status != "pending" {
		t.Fatalf("status after non-admin decisions = %q %v", status, err)
	}
}
