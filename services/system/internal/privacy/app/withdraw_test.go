package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/outbox"
)

type fakeWithdrawStore struct {
	inTx      int
	withdrawn []uuid.UUID
	failHR    error
}

func (s *fakeWithdrawStore) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	s.inTx++
	return fn(ctx)
}

func (s *fakeWithdrawStore) Withdraw(_ context.Context, id uuid.UUID, _ time.Time) error {
	if s.failHR != nil {
		return s.failHR
	}
	s.withdrawn = append(s.withdrawn, id)
	return nil
}

type fakeAccountWithdrawer struct {
	calls []uuid.UUID
	err   error
}

func (a *fakeAccountWithdrawer) WithdrawAccount(_ context.Context, id uuid.UUID) error {
	a.calls = append(a.calls, id)
	return a.err
}

type fakeOutbox struct{ events []string }

func (o *fakeOutbox) Publish(_ context.Context, topic string, _ uuid.UUID, _ any) error {
	o.events = append(o.events, topic)
	return nil
}

var _ outbox.Publisher = (*fakeOutbox)(nil)

// TestWithdrawCallsAccountsAfterHR は、KOS の退会のあとに Kosensai ID の退会を呼ぶことを確かめる。
func TestWithdrawCallsAccountsAfterHR(t *testing.T) {
	person := uuid.New()
	st := &fakeWithdrawStore{}
	acc := &fakeAccountWithdrawer{}
	ob := &fakeOutbox{}
	w := &Withdrawals{Store: st, Now: time.Now, Accounts: acc, Outbox: ob}
	if err := w.Withdraw(context.Background(), person); err != nil {
		t.Fatal(err)
	}
	if len(st.withdrawn) != 1 || len(acc.calls) != 1 || acc.calls[0] != person || len(ob.events) != 0 {
		t.Fatalf("withdrawn=%v accounts=%v retries=%v", st.withdrawn, acc.calls, ob.events)
	}
}

// TestWithdrawFailureSchedulesRetry は、Kosensai ID の退会が失敗しても KOS の退会は成功し、再試行が予約されることを確かめる。
func TestWithdrawFailureSchedulesRetry(t *testing.T) {
	person := uuid.New()
	st := &fakeWithdrawStore{}
	acc := &fakeAccountWithdrawer{err: errors.New("accounts down")}
	ob := &fakeOutbox{}
	w := &Withdrawals{Store: st, Now: time.Now, Accounts: acc, Outbox: ob}
	if err := w.Withdraw(context.Background(), person); err != nil {
		t.Fatalf("KOS withdraw must succeed: %v", err)
	}
	if len(st.withdrawn) != 1 || len(ob.events) != 1 || ob.events[0] != TopicAccountWithdraw {
		t.Fatalf("withdrawn=%v retries=%v", st.withdrawn, ob.events)
	}
	// 再試行の購読者は、同じ人の退会を呼ぶ
	if err := (AccountWithdrawSubscriber{Accounts: acc}).Handle(context.Background(), outbox.Event{AggregateID: person}); err == nil {
		t.Fatal("handler must return the accounts error so the outbox retries")
	}
	acc.err = nil
	if err := (AccountWithdrawSubscriber{Accounts: acc}).Handle(context.Background(), outbox.Event{AggregateID: person}); err != nil {
		t.Fatal(err)
	}
}

// TestWithdrawHRFailureDoesNotCallAccounts は、KOS の退会が失敗したら Kosensai ID を退会させないことを確かめる（片方だけ消えない）。
func TestWithdrawHRFailureDoesNotCallAccounts(t *testing.T) {
	acc := &fakeAccountWithdrawer{}
	w := &Withdrawals{Store: &fakeWithdrawStore{failHR: errors.New("db")}, Now: time.Now, Accounts: acc, Outbox: &fakeOutbox{}}
	if err := w.Withdraw(context.Background(), uuid.New()); err == nil {
		t.Fatal("expected error")
	}
	if len(acc.calls) != 0 {
		t.Fatalf("accounts called after KOS failure: %v", acc.calls)
	}
}
