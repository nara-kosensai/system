package domain

import (
	"testing"
	"time"
)

func TestNeedsSync(t *testing.T) {
	now := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	recent, old := now.Add(-time.Minute), now.Add(-Refresh)
	ab := []string{"a@x.test", "b@x.test"}
	for name, c := range map[string]struct {
		s      State
		emails []string
		want   bool
	}{
		"未同期で誰もいない（Cloudflare の一覧に触らない）": {State{}, nil, false},
		"未同期で人がいる":     {State{}, ab, true},
		"同じ一覧（並びだけ違う）": {State{Hash: Hash([]string{"b@x.test", "a@x.test"}), SyncedAt: &recent}, ab, false},
		"人が変わった":       {State{Hash: Hash(ab), SyncedAt: &recent}, ab[:1], true},
		"全員が外れた":       {State{Hash: Hash(ab), SyncedAt: &recent}, nil, true},
		"前回は失敗":        {State{Hash: Hash(ab), SyncedAt: &recent, Error: FailAuth}, ab, true},
		"時間がたった":       {State{Hash: Hash(ab), SyncedAt: &old}, ab, true},
	} {
		if got := c.s.NeedsSync(c.emails, now); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
