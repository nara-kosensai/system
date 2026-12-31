package domain

import (
	"testing"
	"time"
)

// 段の期限（12-FR-21）: 段の開始から3営業日後、期限の日の翌日から超過。
func TestStageOverdue(t *testing.T) {
	cal := NewCalendar(nil)
	started := time.Date(2026, 12, 18, 10, 0, 0, 0, JST) // 金曜
	due := StageDueAt(started, 3, cal)
	if want := time.Date(2026, 12, 23, 0, 0, 0, 0, JST); !due.Equal(want) { // 水曜
		t.Fatalf("due = %v, want %v", due, want)
	}
	if StageOverdue(due, time.Date(2026, 12, 23, 23, 0, 0, 0, JST)) {
		t.Error("the due day itself should not be overdue")
	}
	if !StageOverdue(due, time.Date(2026, 12, 24, 8, 0, 0, 0, JST)) {
		t.Error("the morning after the due day should be overdue")
	}
}
