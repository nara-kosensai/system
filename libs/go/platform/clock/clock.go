// Package clock は現在時刻の取得を抽象化し、テストで差し替えられるようにする（01-FR-17）。
package clock

import (
	"sync"
	"time"
)

// Clock は現在時刻を返す。
type Clock interface{ Now() time.Time }

// System は実時間を返す Clock。
type System struct{}

func (System) Now() time.Time { return time.Now() }

// Fake はテスト用の Clock。Advance で時刻を進められる。
type Fake struct {
	mu sync.Mutex
	t  time.Time
}

func NewFake(t time.Time) *Fake { return &Fake{t: t} }

func (f *Fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.t
}

func (f *Fake) Advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.t = f.t.Add(d)
}
