package domain

import (
	"errors"
	"time"
)

// ErrInvalidCalendar は、休業日の表の内容が正しくないとき（同じ日が二度・備考が長すぎる・期間が不正など）。
var ErrInvalidCalendar = errors.New("notify: invalid business calendar")

// Calendar は休業日の集まり（12-FR-22）。土日は常に休みとして扱い、ここには祝日と学校の休業日を入れる。
type Calendar struct {
	closed map[int64]bool
}

// NewCalendar は、休業日（日付の値は何時でもよい。日本時間の日付で数える）の集まりを作る。
func NewCalendar(closedDays []time.Time) Calendar {
	c := Calendar{closed: make(map[int64]bool, len(closedDays))}
	for _, d := range closedDays {
		c.closed[dayNumber(d)] = true
	}
	return c
}

// IsBusinessDay は、その日（日本時間の日付）が営業日か。
func (c Calendar) IsBusinessDay(t time.Time) bool {
	switch t.In(JST).Weekday() {
	case time.Saturday, time.Sunday:
		return false
	}
	return !c.closed[dayNumber(t)]
}

// AddBusinessDays は、from の日付から n 営業日後の日（日本時間の0時）を返す。from 当日は数えない。
// 例: 金曜から3営業日後は、土日を飛ばして次の水曜になる。n が 0 以下なら from の日付をそのまま返す。
func (c Calendar) AddBusinessDays(from time.Time, n int) time.Time {
	y, m, d := from.In(JST).Date()
	day := time.Date(y, m, d, 0, 0, 0, 0, JST)
	for n > 0 {
		day = day.AddDate(0, 0, 1)
		if c.IsBusinessDay(day) {
			n--
		}
	}
	return day
}
