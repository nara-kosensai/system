package ratelimit_test

import (
	"context"
	"testing"
	"time"

	"github.com/fumikun/hr/libs/go/platform/ratelimit"
	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
)

// レート制限（19-FR-30）: 窓の中で上限まで許し、超えたら待ち時間を返す。窓を過ぎると枠が戻る。キーごとに数える。
func TestSlidingWindow(t *testing.T) {
	pool := testdb.New(t, true)
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	l := &ratelimit.Limiter{R: tx.NewRunner(pool), Now: func() time.Time { return now }}
	ctx := context.Background()
	rule := ratelimit.Rule{Name: "login", Limit: 3, Window: time.Minute}

	for i := 0; i < 3; i++ {
		d, err := l.Allow(ctx, rule, "ip:203.0.113.0")
		if err != nil || !d.Allowed {
			t.Fatalf("hit %d: allowed=%v err=%v", i+1, d.Allowed, err)
		}
	}
	d, err := l.Allow(ctx, rule, "ip:203.0.113.0")
	if err != nil || d.Allowed {
		t.Fatalf("4th hit should be limited: %+v %v", d, err)
	}
	if d.RetryAfter <= 0 || d.RetryAfter > time.Minute {
		t.Errorf("RetryAfter = %v, want within the window", d.RetryAfter)
	}
	// 別のキーは別に数える
	if d, _ := l.Allow(ctx, rule, "ip:198.51.100.0"); !d.Allowed {
		t.Error("another key should not be limited")
	}
	// 窓を過ぎると、また許す
	now = now.Add(time.Minute + time.Second)
	if d, _ := l.Allow(ctx, rule, "ip:203.0.113.0"); !d.Allowed {
		t.Error("after the window the key should be allowed again")
	}
	if _, err := l.Allow(ctx, ratelimit.Rule{Name: "bad"}, "x"); err == nil {
		t.Error("invalid rule should be an error")
	}
	if n, err := l.Cleanup(ctx, time.Minute); err != nil || n == 0 {
		t.Errorf("Cleanup removed %d, err %v", n, err)
	}
}
