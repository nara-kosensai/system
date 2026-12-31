package outbox_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/outbox"
	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
)

type sub struct {
	name  string
	calls atomic.Int32
	fail  atomic.Bool
	r     *tx.PgxRunner
}

func (s *sub) Name() string  { return s.name }
func (s *sub) Topic() string { return "t.happened" }
func (s *sub) Handle(ctx context.Context, ev outbox.Event) error {
	s.calls.Add(1)
	// DB への副作用（配信済みの記録と同じトランザクション）
	if _, err := s.r.Querier(ctx).Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1, '1')`, s.name+ev.ID.String()); err != nil {
		return err
	}
	if s.fail.Load() {
		return errors.New("temporary")
	}
	return nil
}

func TestPublishRequiresTx(t *testing.T) {
	st := outbox.NewStore(idgen.V7{}, clock.System{})
	if err := st.Publish(context.Background(), "x", uuid.New(), nil); !errors.Is(err, tx.ErrNoTx) {
		t.Fatal(err)
	}
}

func TestDispatchIdempotentAndRetry(t *testing.T) {
	ctx := context.Background()
	r := tx.NewRunner(testdb.New(t, true))
	clk := clock.NewFake(time.Now())
	a := &sub{name: "a", r: r}
	b := &sub{name: "b", r: r}
	b.fail.Store(true)
	d := outbox.NewDispatcher(r, clk, slog.New(slog.NewTextHandler(io.Discard, nil)), a, b)
	st := outbox.NewStore(idgen.V7{}, clk)

	// 業務の更新がロールバックされたら、イベントも出ない
	_ = r.Run(ctx, func(ctx context.Context) error {
		_ = st.Publish(ctx, "t.happened", uuid.New(), map[string]int{"n": 0})
		return errors.New("rollback")
	})
	if err := r.Run(ctx, func(ctx context.Context) error {
		return st.Publish(ctx, "t.happened", uuid.New(), map[string]int{"n": 1})
	}); err != nil {
		t.Fatal(err)
	}

	if n, err := d.DispatchBatch(ctx, 10); err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	// b が失敗: a は配信済み、b の副作用は巻き戻る。バックオフ中は再配信しない
	if n, _ := d.DispatchBatch(ctx, 10); n != 0 {
		t.Fatal("バックオフ中に再配信した")
	}
	b.fail.Store(false)
	clk.Advance(time.Minute)
	if n, err := d.DispatchBatch(ctx, 10); err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if a.calls.Load() != 1 {
		t.Fatalf("a が %d 回呼ばれた（冪等でない）", a.calls.Load())
	}
	if b.calls.Load() != 2 {
		t.Fatalf("b が %d 回", b.calls.Load())
	}
	var rows int
	_ = r.Pool.QueryRow(ctx, `SELECT count(*) FROM settings`).Scan(&rows)
	if rows != 2 {
		t.Fatalf("副作用が %d 件（a と b の1件ずつのはず）", rows)
	}
	var attempts int
	var dispatched bool
	_ = r.Pool.QueryRow(ctx, `SELECT attempts, dispatched_at IS NOT NULL FROM outbox_events`).Scan(&attempts, &dispatched)
	if attempts != 2 || !dispatched {
		t.Fatalf("attempts=%d dispatched=%v", attempts, dispatched)
	}
}

// 同じ outbox_events を2つの範囲の Dispatcher で配ると、互いのイベントを取らない。
// プレフィックスの `_` と `%` は文字どおりに扱う（LIKE にしない）。
func TestDispatcherTopicScopes(t *testing.T) {
	ctx := context.Background()
	r := tx.NewRunner(testdb.New(t, true))
	clk := clock.NewFake(time.Now())
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	st := outbox.NewStore(idgen.V7{}, clk)

	pos := &sub{name: "pos-sub", r: r}
	hr := &sub{name: "hr-sub", r: r}
	posTopic := &scopedSub{sub: pos, topic: "pos.participation.suspended"}
	hrTopic := &scopedSub{sub: hr, topic: "notify.pos-notice"}
	// 同じ表に、POS の範囲・KOS の範囲のどちらにも入るイベントと、`_` `%` を含むが一致しないトピックを入れる
	topics := []string{"pos.participation.suspended", "notify.pos-notice", "posx.other", "pos_x.other", "pos%x.other", "pos.sold"}
	if err := r.Run(ctx, func(ctx context.Context) error {
		for _, tp := range topics {
			if err := st.Publish(ctx, tp, uuid.New(), map[string]int{"n": 1}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	posD := outbox.NewDispatcher(r, clk, quiet, posTopic).WithTopicScope("pos.", "")
	hrD := outbox.NewDispatcher(r, clk, quiet, hrTopic).WithTopicScope("", "pos.")
	// POS の範囲の Dispatcher は pos. のものだけ、KOS の範囲は pos. 以外だけを取る
	if n, err := posD.DispatchBatch(ctx, 100); err != nil || n != 2 {
		t.Fatalf("POS 側: n=%d err=%v（pos.participation.suspended と pos.sold の2件のはず）", n, err)
	}
	if n, err := hrD.DispatchBatch(ctx, 100); err != nil || n != 4 {
		t.Fatalf("KOS 側: n=%d err=%v（pos. 以外の4件のはず）", n, err)
	}
	if pos.calls.Load() != 1 || hr.calls.Load() != 1 {
		t.Fatalf("購読者の呼び出し: pos=%d hr=%d（それぞれ1件のはず）", pos.calls.Load(), hr.calls.Load())
	}
	var undispatched int
	_ = r.Pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE dispatched_at IS NULL`).Scan(&undispatched)
	if undispatched != 0 {
		t.Fatalf("配られていないイベントが %d 件", undispatched)
	}
}

// scopedSub は、テストで購読者のトピックを決める。
type scopedSub struct {
	*sub
	topic string
}

func (s *scopedSub) Topic() string { return s.topic }
