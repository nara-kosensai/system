package app_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/identity/app"
	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
	"github.com/fumikun/hr/services/accounts/internal/identity/port"
)

// fakeTOTP は認証アプリの登録の代わり。Remove で登録を消す。
type fakeTOTP struct {
	mu       sync.Mutex
	enrolled bool
	codes    int
	removed  []uuid.UUID
}

func (f *fakeTOTP) Enrolled(_ context.Context, _ uuid.UUID) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.enrolled, nil
}

func (f *fakeTOTP) RecoveryCodesLeft(_ context.Context, _ uuid.UUID) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.codes, nil
}

func (f *fakeTOTP) Remove(_ context.Context, person uuid.UUID, _ *port.Principal, _ app.Meta) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.enrolled, f.codes = false, 0
	f.removed = append(f.removed, person)
	return nil
}

// fakeNotifier は本人への通知を覚える。
type fakeNotifier struct {
	mu    sync.Mutex
	calls []uuid.UUID
}

func (n *fakeNotifier) Notify(_ context.Context, person uuid.UUID, _, _ string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.calls = append(n.calls, person)
	return nil
}

// 管理者の申請を別の管理者が承認すると、認証アプリの登録が消え、全セッションが失効し、本人に通知される（05-FR-16・17）。
func TestTOTPResetDualControl(t *testing.T) {
	e := newEnv(t)
	e.user(t, "admin@example.test", true, true)
	e.user(t, "admin2@example.test", true, true)
	e.user(t, "member@example.test", false, true)
	a1 := adminOf(t, e, "admin@example.test")
	a2 := adminOf(t, e, "admin2@example.test")
	member, err := e.svc.Store.PersonByEmail(e.ctx, "member@example.test")
	if err != nil {
		t.Fatal(err)
	}
	tf := &fakeTOTP{enrolled: true}
	nf := &fakeNotifier{}
	e.svc.TOTP, e.svc.Notifier = tf, nf
	// 本人のセッションを作る（承認で全部失効すること）
	e.dev(t, "member@example.test")

	// 管理者でなければ申請できない
	if _, err := e.svc.RequestTOTPReset(e.ctx, &port.Principal{PersonID: member.ID}, member.ID, domain.VerificationInPerson, "", e.m); !errors.Is(err, domain.ErrNotAllowed) {
		t.Fatalf("管理者でない申請: %v", err)
	}
	// 本人確認の方法の誤りは 400 相当
	if _, err := e.svc.RequestTOTPReset(e.ctx, a1, member.ID, "passport", "", e.m); !errors.Is(err, domain.ErrVerificationInvalid) {
		t.Fatalf("本人確認の誤り: %v", err)
	}

	d, err := e.svc.RequestTOTPReset(e.ctx, a1, member.ID, domain.VerificationIDCard, "", e.m)
	if err != nil {
		t.Fatal(err)
	}
	if d.Action != domain.ActionPersonTOTPReset {
		t.Fatalf("申請の操作: %s", d.Action)
	}
	// 申請した人は承認できない
	if err := e.svc.ApproveDual(e.ctx, a1, d.ID, e.m); !errors.Is(err, domain.ErrSelf) {
		t.Fatalf("申請した人の承認: %v", err)
	}
	if len(tf.removed) != 0 {
		t.Fatal("承認の前に登録が消えた")
	}
	// 別の管理者が承認すると、登録が消え、セッションが失効し、本人に通知される
	if err := e.svc.ApproveDual(e.ctx, a2, d.ID, e.m); err != nil {
		t.Fatalf("別の管理者の承認: %v", err)
	}
	if len(tf.removed) != 1 || tf.removed[0] != uuid.UUID(member.ID) {
		t.Fatalf("登録の解除: %v", tf.removed)
	}
	var live int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM session WHERE person_id = $1 AND revoked_at IS NULL`, uuid.UUID(member.ID)).Scan(&live); err != nil {
		t.Fatal(err)
	}
	if live != 0 {
		t.Fatalf("失効していないセッション: %d", live)
	}
	if len(nf.calls) != 1 || nf.calls[0] != uuid.UUID(member.ID) {
		t.Fatalf("通知: %v", nf.calls)
	}
	var n int
	if err := e.pool.QueryRow(e.ctx, `SELECT count(*) FROM audit_event WHERE action = 'identity.person.totp_reset' AND resource_id = $1`, uuid.UUID(member.ID).String()).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("操作の記録: %d", n)
	}
	// 決まった申請は、もう一度承認できない
	if err := e.svc.ApproveDual(e.ctx, a2, d.ID, e.m); !errors.Is(err, domain.ErrDualDecided) {
		t.Fatalf("二度目の承認: %v", err)
	}
}

// リカバリーコードかパスキーが残っている人、登録のない人は、解除の申請を受けない（05-FR-16）。
func TestTOTPResetRefusesWhenRecoveryPossible(t *testing.T) {
	e := newEnv(t)
	e.user(t, "admin@example.test", true, true)
	e.user(t, "member@example.test", false, true)
	a1 := adminOf(t, e, "admin@example.test")
	member, err := e.svc.Store.PersonByEmail(e.ctx, "member@example.test")
	if err != nil {
		t.Fatal(err)
	}
	// 登録がない
	e.svc.TOTP = &fakeTOTP{}
	if _, err := e.svc.RequestTOTPReset(e.ctx, a1, member.ID, domain.VerificationIDCard, "", e.m); !errors.Is(err, domain.ErrTOTPResetNotAllowed) {
		t.Fatalf("登録がない人の申請: %v", err)
	}
	// リカバリーコードが残っている
	e.svc.TOTP = &fakeTOTP{enrolled: true, codes: 3}
	if _, err := e.svc.RequestTOTPReset(e.ctx, a1, member.ID, domain.VerificationIDCard, "", e.m); !errors.Is(err, domain.ErrTOTPResetNotAllowed) {
		t.Fatalf("リカバリーコードがある人の申請: %v", err)
	}
	// パスキーが残っている
	e.svc.TOTP = &fakeTOTP{enrolled: true}
	e.register(t, &port.Principal{PersonID: member.ID, Email: "member@example.test"})
	if _, err := e.svc.RequestTOTPReset(e.ctx, a1, member.ID, domain.VerificationIDCard, "", e.m); !errors.Is(err, domain.ErrTOTPResetNotAllowed) {
		t.Fatalf("パスキーがある人の申請: %v", err)
	}
}
