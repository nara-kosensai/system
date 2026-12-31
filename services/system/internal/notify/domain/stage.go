package domain

import "time"

// StageDueAt は、審査プロセスの期限（12-FR-21・SPEC-11 11-FR-11）。
// 段が始まった日から businessDays 営業日後の日の終わりを期限とする。
func StageDueAt(started time.Time, businessDays int, cal Calendar) time.Time {
	return cal.AddBusinessDays(started, businessDays)
}

// StageOverdue は、段の期限を過ぎたか（日本時間の日付で、期限の日より後なら過ぎた）。
func StageOverdue(due, now time.Time) bool {
	return dayNumber(now) > dayNumber(due)
}
