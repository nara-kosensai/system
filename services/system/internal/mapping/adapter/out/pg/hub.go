package pg

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/listen"
)

// 同時に開ける変更の通知（SSE）の上限。1人が大量に開いて、資源を使い切るのを防ぐ（旧 Hono と同じ値）。
const (
	MaxPerPerson = 3
	MaxTotal     = 200
)

// ErrTooMany は接続の上限を超えた。
var ErrTooMany = errors.New("mapping: too many simultaneous connections")

// Hub は LISTEN で受けた変更を、このサーバーの画面（購読者）に配る。
// 変更の中身は見ない（画面は印の一覧を取り直す）。複数台でも、どの台の書き込みも全台の購読者に届く（16-FR-31）。
type Hub struct {
	Pool *pgxpool.Pool
	Log  *slog.Logger

	mu        sync.Mutex
	subs      map[*Sub]struct{}
	perPerson map[uuid.UUID]int
	closed    bool
}

// Sub は1本の接続。C に印が変わったことが届く。Gone は外された（停止）ときに閉じる。
type Sub struct {
	C      chan struct{}
	Gone   chan struct{}
	person uuid.UUID
	once   sync.Once
}

func (s *Sub) drop() { s.once.Do(func() { close(s.Gone) }) }

// Subscribe は購読を始める。人ごとの上限か全体の上限を超えたら ErrTooMany。
func (h *Hub) Subscribe(person uuid.UUID) (*Sub, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, errors.New("mapping: hub stopped")
	}
	if h.subs == nil {
		h.subs, h.perPerson = map[*Sub]struct{}{}, map[uuid.UUID]int{}
	}
	if h.perPerson[person] >= MaxPerPerson || len(h.subs) >= MaxTotal {
		return nil, ErrTooMany
	}
	s := &Sub{C: make(chan struct{}, 1), Gone: make(chan struct{}), person: person}
	h.subs[s] = struct{}{}
	h.perPerson[person]++
	return s, nil
}

// Unsubscribe は購読を外す。外した後は同じ人の上限が空く。
func (h *Hub) Unsubscribe(s *Sub) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.subs[s]; !ok {
		return
	}
	delete(h.subs, s)
	h.perPerson[s.person]--
	if h.perPerson[s.person] <= 0 {
		delete(h.perPerson, s.person)
	}
	s.drop()
}

// Close は全購読を外す（サーバーの停止。SSE の要求が停止を待たせないように）。
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for s := range h.subs {
		s.drop()
	}
	h.subs, h.perPerson = map[*Sub]struct{}{}, map[uuid.UUID]int{}
}

// Changed は、このサーバーの購読者に変更を知らせる。通知が重なったときは一度にまとめる（画面は取り直すだけだから）。
func (h *Hub) Changed() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		select {
		case s.C <- struct{}{}:
		default:
		}
	}
}

// Run は LISTEN を続ける（サーバーの起動時に、ctx が終わるまで動かす）。
func (h *Hub) Run(ctx context.Context) {
	listen.Run(ctx, h.Pool, Channel, h.Log, h.Changed, func(string) { h.Changed() })
}
