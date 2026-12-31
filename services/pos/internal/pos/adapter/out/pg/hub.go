package pg

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/services/pos/internal/pos/app"
)

// ErrTooMany は1人あたりの接続数の上限を超えた（16-FR-32 と同じ考え方）。
var ErrTooMany = errors.New("pos: too many simultaneous connections")

// MaxStreamsPerPerson は1人あたりの SSE の同時接続の上限。Shared Worker で1本にまとめるので、普段は1〜2本。
const MaxStreamsPerPerson = 10

// Hub は PostgreSQL の LISTEN で受けた通知を、このレプリカの購読者に配る（21-NFR-02）。
// 最初の購読で LISTEN を始め、切れたらつなぎ直す。つなぎ直した直後は全購読者に resync を送る（画面は取り直す）。
type Hub struct {
	Pool *pgxpool.Pool
	Log  *slog.Logger

	mu      sync.Mutex
	subs    map[*Sub]struct{}
	persons map[uuid.UUID]int
	started bool
	closed  bool
	cancel  context.CancelFunc
	done    chan struct{}
	// ready は最初の LISTEN が済んだら閉じる（購読の直後の通知を取りこぼさないように）
	ready     chan struct{}
	readyOnce sync.Once
}

// readyWait は最初の LISTEN を待つ上限。
const readyWait = 3 * time.Second

// Sub は1つの購読。Shop が Nil なら全店舗（委員会の一覧）。
type Sub struct {
	C      chan app.Event
	shop   uuid.UUID
	person uuid.UUID
	once   sync.Once
	// Gone は購読が外された（遅れすぎ・停止）ときに閉じる
	Gone chan struct{}
}

func (s *Sub) drop() { s.once.Do(func() { close(s.Gone) }) }

// Subscribe は購読を始める。最初の購読は LISTEN が始まるまで待つ（最大 readyWait）。
func (h *Hub) Subscribe(person, shop uuid.UUID) (*Sub, error) {
	s, ready, err := h.subscribe(person, shop)
	if err != nil {
		return nil, err
	}
	select {
	case <-ready:
	case <-time.After(readyWait):
	}
	return s, nil
}

func (h *Hub) subscribe(person, shop uuid.UUID) (*Sub, chan struct{}, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, nil, errors.New("pos: stopped")
	}
	if h.persons == nil {
		h.subs, h.persons = map[*Sub]struct{}{}, map[uuid.UUID]int{}
	}
	if h.persons[person] >= MaxStreamsPerPerson {
		return nil, nil, ErrTooMany
	}
	s := &Sub{C: make(chan app.Event, 64), shop: shop, person: person, Gone: make(chan struct{})}
	h.subs[s] = struct{}{}
	h.persons[person]++
	if !h.started {
		h.started = true
		ctx, cancel := context.WithCancel(context.Background())
		h.cancel, h.done, h.ready = cancel, make(chan struct{}), make(chan struct{})
		go h.listen(ctx)
	}
	return s, h.ready, nil
}

// Unsubscribe は購読を外す。
func (h *Hub) Unsubscribe(s *Sub) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.subs[s]; !ok {
		return
	}
	delete(h.subs, s)
	h.persons[s.person]--
	if h.persons[s.person] <= 0 {
		delete(h.persons, s.person)
	}
	s.drop()
}

// Close は全購読を外し、LISTEN を止める（サーバーの停止で呼ぶ。SSE の要求が停止を待たせないように）。
func (h *Hub) Close() {
	h.mu.Lock()
	h.closed = true
	for s := range h.subs {
		s.drop()
	}
	h.subs = map[*Sub]struct{}{}
	h.persons = map[uuid.UUID]int{}
	cancel, done := h.cancel, h.done
	h.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

func (h *Hub) deliver(ev app.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		if ev.Kind != "resync" && s.shop != uuid.Nil && s.shop != ev.ShopID {
			continue
		}
		select {
		case s.C <- ev:
		default:
			// 遅れすぎた購読は外す。画面は Last-Event-ID でつなぎ直して埋める
			delete(h.subs, s)
			h.persons[s.person]--
			s.drop()
		}
	}
}

func (h *Hub) listen(ctx context.Context) {
	defer close(h.done)
	backoff := 500 * time.Millisecond
	first := true
	for ctx.Err() == nil {
		err := h.listenOnce(ctx, !first)
		first = false
		if ctx.Err() != nil {
			return
		}
		if h.Log != nil {
			h.Log.Warn("pos: LISTEN が切れました。つなぎ直します", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 10*time.Second {
			backoff *= 2
		}
	}
}

func (h *Hub) listenOnce(ctx context.Context, resync bool) error {
	pc, err := h.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	// LISTEN したつなぎはプールに戻さない（ほかの要求に LISTEN が残らないように）
	conn := pc.Hijack()
	defer conn.Close(context.Background())
	if _, err := conn.Exec(ctx, "LISTEN "+Channel); err != nil {
		return err
	}
	h.readyOnce.Do(func() { close(h.ready) })
	if resync {
		h.deliver(app.Event{Kind: "resync", At: time.Now()})
	}
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		ev, err := Decode(n.Payload)
		if err != nil {
			if h.Log != nil {
				h.Log.Warn("pos: 通知を取得できませんでした", "err", err)
			}
			continue
		}
		h.deliver(ev)
	}
}
