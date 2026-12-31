// Package outbox はトランザクショナル・アウトボックスを実装する（01-FR-11）。
//
// ドメインイベントは業務の更新と同じトランザクションで outbox_events に書く（Publish）。
// Dispatcher がそれを取り出し、トピックの購読者へ配る。配信は少なくとも1回なので、
// 購読者の DB への副作用は、配信済みの記録（outbox_deliveries）と同じトランザクションで書いて1回だけにする。
// メールなど DB の外への副作用は、購読者が event_id で冪等にする。
package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/tx"
)

// Event は配られるイベント。
type Event struct {
	ID          uuid.UUID
	Topic       string
	AggregateID uuid.UUID
	Payload     json.RawMessage
	CreatedAt   time.Time
	Attempt     int // 1 から
}

// Publisher はイベントを書く。トランザクションの中でだけ呼べる。
type Publisher interface {
	Publish(ctx context.Context, topic string, aggregateID uuid.UUID, payload any) error
}

// Subscriber はトピックのイベントを処理する。Name は配信済みの記録のキーなので変えない。
type Subscriber interface {
	Name() string
	Topic() string
	Handle(ctx context.Context, ev Event) error
}

// Store は Publisher の実装。
type Store struct {
	IDs   idgen.Generator
	Clock clock.Clock
}

func NewStore(ids idgen.Generator, c clock.Clock) *Store { return &Store{IDs: ids, Clock: c} }

func (s *Store) Publish(ctx context.Context, topic string, aggregateID uuid.UUID, payload any) error {
	t, ok := tx.From(ctx)
	if !ok {
		return fmt.Errorf("outbox.Publish(%s): %w", topic, tx.ErrNoTx)
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("outbox: payload: %w", err)
	}
	_, err = t.Exec(ctx, `INSERT INTO outbox_events (id, topic, aggregate_id, payload, created_at, next_attempt_at) VALUES ($1, $2, $3, $4, $5, $5)`,
		s.IDs.New(), topic, aggregateID, b, s.Clock.Now())
	return err
}

// Dispatcher は未配信のイベントを購読者に配る。
type Dispatcher struct {
	Runner      tx.Runner
	Clock       clock.Clock
	Log         *slog.Logger
	subs        map[string][]Subscriber
	MaxAttempts int           // これを超えたら諦める（dead）。既定 10
	BaseBackoff time.Duration // 指数バックオフの基準。既定 5s
	Interval    time.Duration // 空のときの待ち時間。既定 1s
	// OnlyPrefix が空でないとき、そのプレフィックスで始まるトピックだけを取る。
	// ExceptPrefix が空でないとき、そのプレフィックスで始まるトピックは取らない（dispatched にもしない）。
	// 同じ outbox_events を複数のプロセスで配るときに、互いのイベントを捨てないために使う。
	OnlyPrefix   string
	ExceptPrefix string
}

// WithTopicScope は、このプロセスが配るトピックの範囲を決める（空の文字列は範囲を広げない）。
func (d *Dispatcher) WithTopicScope(only, except string) *Dispatcher {
	d.OnlyPrefix = only
	d.ExceptPrefix = except
	return d
}

func NewDispatcher(r tx.Runner, c clock.Clock, log *slog.Logger, subs ...Subscriber) *Dispatcher {
	d := &Dispatcher{Runner: r, Clock: c, Log: log, subs: map[string][]Subscriber{}, MaxAttempts: 10, BaseBackoff: 5 * time.Second, Interval: time.Second}
	for _, s := range subs {
		d.subs[s.Topic()] = append(d.subs[s.Topic()], s)
	}
	return d
}

// Run は ctx が終わるまで配り続ける。
func (d *Dispatcher) Run(ctx context.Context) error {
	for {
		n, err := d.DispatchBatch(ctx, 50)
		if err != nil && ctx.Err() == nil {
			d.Log.ErrorContext(ctx, "outbox: dispatch", "err", err)
		}
		if n > 0 {
			continue
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(d.Interval):
		}
	}
}

// DispatchBatch は最大 limit 件を、1件1トランザクションで配る。配れた件数を返す。
func (d *Dispatcher) DispatchBatch(ctx context.Context, limit int) (int, error) {
	n := 0
	for range limit {
		did, err := d.dispatchOne(ctx)
		if err != nil {
			return n, err
		}
		if !did {
			break
		}
		n++
	}
	return n, nil
}

var errNone = errors.New("none")

func (d *Dispatcher) dispatchOne(ctx context.Context) (bool, error) {
	var handled bool
	var failure error
	var ev Event
	err := d.Runner.Run(ctx, func(ctx context.Context) error {
		t, _ := tx.From(ctx)
		err := t.QueryRow(ctx, `SELECT id, topic, aggregate_id, payload, created_at, attempts + 1
		  FROM outbox_events
		  WHERE dispatched_at IS NULL AND next_attempt_at <= $1 AND attempts < $2
		    AND ($3 = '' OR left(topic, length($3)) = $3)
		    AND ($4 = '' OR left(topic, length($4)) <> $4)
		  ORDER BY next_attempt_at, id
		  LIMIT 1 FOR UPDATE SKIP LOCKED`, d.Clock.Now(), d.MaxAttempts, d.OnlyPrefix, d.ExceptPrefix).
			Scan(&ev.ID, &ev.Topic, &ev.AggregateID, &ev.Payload, &ev.CreatedAt, &ev.Attempt)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNone
		}
		if err != nil {
			return err
		}
		handled = true
		for _, sub := range d.subs[ev.Topic] {
			if err := d.deliver(ctx, t, sub, ev); err != nil {
				// この購読者の分だけ巻き戻し（セーブポイント）、配信済みの他の購読者の分は残して、後でやり直す
				failure = fmt.Errorf("%s: %w", sub.Name(), err)
				break
			}
		}
		if failure != nil {
			_, err = t.Exec(ctx, `UPDATE outbox_events SET attempts = $2, next_attempt_at = $3, last_error = $4 WHERE id = $1`,
				ev.ID, ev.Attempt, d.Clock.Now().Add(d.backoff(ev.Attempt)), truncate(failure.Error(), 2000))
			return err
		}
		_, err = t.Exec(ctx, `UPDATE outbox_events SET dispatched_at = $2, attempts = $3, last_error = NULL WHERE id = $1`, ev.ID, d.Clock.Now(), ev.Attempt)
		return err
	})
	if errors.Is(err, errNone) {
		return false, nil
	}
	if failure != nil {
		d.Log.WarnContext(ctx, "outbox: subscriber failed", "event_id", ev.ID, "topic", ev.Topic, "attempt", ev.Attempt, "err", failure)
	}
	return handled, err
}

// deliver は購読者を、セーブポイントの中で、まだ配っていなければ呼ぶ。
func (d *Dispatcher) deliver(ctx context.Context, t pgx.Tx, s Subscriber, ev Event) error {
	sp, err := t.Begin(ctx)
	if err != nil {
		return err
	}
	tag, err := sp.Exec(ctx, `INSERT INTO outbox_deliveries (event_id, subscriber) VALUES ($1, $2) ON CONFLICT DO NOTHING`, ev.ID, s.Name())
	if err != nil {
		_ = sp.Rollback(ctx)
		return err
	}
	if tag.RowsAffected() == 0 {
		return sp.Commit(ctx) // 配信済み
	}
	if err := s.Handle(ctx, ev); err != nil {
		_ = sp.Rollback(ctx)
		return err
	}
	return sp.Commit(ctx)
}

func (d *Dispatcher) backoff(attempt int) time.Duration {
	b := time.Duration(float64(d.BaseBackoff) * math.Pow(2, float64(attempt-1)))
	return min(b, time.Hour)
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
