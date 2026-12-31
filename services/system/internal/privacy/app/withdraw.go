package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/outbox"
)

// WithdrawStore は退会（人を匿名化する）口。PostgreSQL 実装は adapter/out/pg にある。
type WithdrawStore interface {
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
	Withdraw(ctx context.Context, personID uuid.UUID, now time.Time) error
}

// AccountWithdrawer は Kosensai ID（accounts）で人を退会させる口（internal/app の glue が accounts の client を入れる）。
// 人が Kosensai ID になければ、退会済みとして nil を返す。冪等。
type AccountWithdrawer interface {
	WithdrawAccount(ctx context.Context, personID uuid.UUID) error
}

// TopicAccountWithdraw は Kosensai ID の退会が失敗したときの再試行（payload は {"personId"}）。
// 配信の購読者の名前は配信済みの記録のキーなので変えない。
const (
	TopicAccountWithdraw      = "privacy.account-withdraw"
	SubscriberAccountWithdraw = "privacy.account-withdraw"
)

// Withdrawals は本人の退会（19-FR-64）。本人が自分で行う。
type Withdrawals struct {
	Store WithdrawStore
	Now   func() time.Time
	// Accounts は Kosensai ID の退会（資格情報・セッション・連携の削除と、匿名化）。nil なら KOS だけを退会させる（開発）
	Accounts AccountWithdrawer
	// Outbox は Kosensai ID の退会の再試行を書く（Accounts が失敗したとき）。Accounts があるときは必ず入れる
	Outbox outbox.Publisher
	Log    *slog.Logger
}

// Withdraw は本人を匿名化して退会させる。消すのは本人を特定する情報とログインの手段で、承認と提出の記録は残す。
// KOS の匿名化がコミットされたあと、Kosensai ID の退会を呼ぶ。失敗したら再試行を outbox に残す（アカウントを生かしたままにしない）。
func (w *Withdrawals) Withdraw(ctx context.Context, personID uuid.UUID) error {
	if err := w.Store.InTx(ctx, func(ctx context.Context) error {
		return w.Store.Withdraw(ctx, personID, w.Now())
	}); err != nil {
		return err
	}
	if w.Accounts == nil {
		return nil
	}
	err := w.Accounts.WithdrawAccount(ctx, personID)
	if err == nil {
		return nil
	}
	if w.Log != nil {
		w.Log.WarnContext(ctx, "退会: Kosensai ID の退会を呼べませんでした。再試行を予約します", "err", err)
	}
	if w.Outbox == nil {
		return err // 再試行を予約できない（配線の誤り）。失敗を呼び出し側に返す
	}
	// 再試行の予約は、KOS の退会と別のトランザクションで書く（呼び出しは成功させる。再試行が後で退会を完了する）
	return w.Store.InTx(ctx, func(ctx context.Context) error {
		return w.Outbox.Publish(ctx, TopicAccountWithdraw, personID, map[string]string{"personId": personID.String()})
	})
}

// AccountWithdrawSubscriber は Kosensai ID の退会の再試行を送る（失敗したら outbox がやり直す）。
type AccountWithdrawSubscriber struct {
	Accounts AccountWithdrawer
}

var _ outbox.Subscriber = AccountWithdrawSubscriber{}

// Name は配信済みの記録のキー（変えない）。
func (AccountWithdrawSubscriber) Name() string { return SubscriberAccountWithdraw }

// Topic は購読するトピック。
func (AccountWithdrawSubscriber) Topic() string { return TopicAccountWithdraw }

// Handle は退会を送る。
func (s AccountWithdrawSubscriber) Handle(ctx context.Context, ev outbox.Event) error {
	return s.Accounts.WithdrawAccount(ctx, ev.AggregateID)
}
