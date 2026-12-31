package domain

import (
	"testing"
	"time"
)

// 営業日（12-FR-22）: 土日と休業日を飛ばして数える。
func TestAddBusinessDays(t *testing.T) {
	holiday := time.Date(2026, 12, 23, 0, 0, 0, 0, JST) // 水曜（例: 学校の休業日）
	c := NewCalendar([]time.Time{holiday})
	cases := []struct {
		name string
		from time.Time
		n    int
		want time.Time
	}{
		{"金曜から3営業日後は、土日と休業日を飛ばして木曜", time.Date(2026, 12, 18, 9, 0, 0, 0, JST), 3, time.Date(2026, 12, 24, 0, 0, 0, 0, JST)},
		{"月曜から3営業日後は、休業日の水曜を飛ばして金曜", time.Date(2026, 12, 21, 0, 0, 0, 0, JST), 3, time.Date(2026, 12, 25, 0, 0, 0, 0, JST)},
		{"0営業日は同じ日", time.Date(2026, 12, 19, 15, 0, 0, 0, JST), 0, time.Date(2026, 12, 19, 0, 0, 0, 0, JST)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := c.AddBusinessDays(tc.from, tc.n); !got.Equal(tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// 日本時間の日付で判定する（UTC の 23 時は翌日）。
func TestIsBusinessDayJST(t *testing.T) {
	c := NewCalendar(nil)
	// 日本時間 2026-12-19（土）0:30 は UTC 12/18（金）15:30 だが、土曜なので休み
	if c.IsBusinessDay(time.Date(2026, 12, 18, 15, 30, 0, 0, time.UTC)) {
		t.Error("JST Saturday should not be a business day")
	}
	if !c.IsBusinessDay(time.Date(2026, 12, 21, 0, 0, 0, 0, JST)) {
		t.Error("Monday should be a business day")
	}
}
