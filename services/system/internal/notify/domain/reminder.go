package domain

import "time"

// 督促の種類（SPEC-12 12-FR-20）。
const (
	ReminderWeekBefore = "week_before" // 締切の7日前
	ReminderDayBefore  = "day_before"  // 締切の前日
	ReminderOverdue    = "overdue"     // 締切を過ぎた翌朝
)

// JST は督促の日付を数える時刻帯（毎朝8時の定期ジョブは日本時間で動く）。
var JST = time.FixedZone("JST", 9*60*60)

// ReminderKindsOn は、今日（now の日本時間の日付）に送る督促の種類を返す。
// 締切の日付と今日の差で決まる。同じ日に複数の種類が当たることはない。
func ReminderKindsOn(due, now time.Time) []string {
	diff := dayNumber(due) - dayNumber(now)
	switch diff {
	case 7:
		return []string{ReminderWeekBefore}
	case 1:
		return []string{ReminderDayBefore}
	case -1:
		return []string{ReminderOverdue}
	}
	return nil
}

// dayNumber は日本時間の日付を、通し番号（日数）にする。
func dayNumber(t time.Time) int64 {
	y, m, d := t.In(JST).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400
}
