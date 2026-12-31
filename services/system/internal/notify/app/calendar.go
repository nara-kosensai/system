package app

import (
	"context"
	"time"
	"unicode/utf8"

	"github.com/fumikun/hr/services/system/internal/notify/domain"
)

// 休業日の表の上限（12-FR-22）。一度に書ける日数と、読む期間の長さ。
const (
	maxCalendarDays  = 400
	maxCalendarNote  = 100
	maxCalendarRange = 400
)

// CalendarDay は休業日の表の一行。IsHoliday が偽なら、その日は営業日として扱う。
type CalendarDay struct {
	Day       time.Time // 日本時間の0時
	IsHoliday bool
	Note      string
}

// CalendarStore は休業日の表の保存先。
type CalendarStore interface {
	// ListDays は [from, to) の行を、日付の順に返す
	ListDays(ctx context.Context, from, to time.Time) ([]CalendarDay, error)
	// UpsertDays は行を書く（同じ日は上書き）
	UpsertDays(ctx context.Context, days []CalendarDay) error
}

// CalendarService は休業日の表を読み書きする（12-FR-22。管理者だけが書く。認可は API の宣言で決まる）。
type CalendarService struct {
	Store CalendarStore
}

// List は期間の休業日の表を返す。from は含み、to は含まない。
func (s *CalendarService) List(ctx context.Context, from, to time.Time) ([]CalendarDay, error) {
	from, to = jstDay(from), jstDay(to)
	if !from.Before(to) || int(to.Sub(from).Hours()/24) > maxCalendarRange {
		return nil, domain.ErrInvalidCalendar
	}
	return s.Store.ListDays(ctx, from, to)
}

// Set は休業日を書く。同じ日が二度あれば不正。備考は 100 字まで。
func (s *CalendarService) Set(ctx context.Context, days []CalendarDay) error {
	if len(days) > maxCalendarDays {
		return domain.ErrInvalidCalendar
	}
	seen := make(map[time.Time]bool, len(days))
	out := make([]CalendarDay, 0, len(days))
	for _, d := range days {
		day := jstDay(d.Day)
		if seen[day] || utf8.RuneCountInString(d.Note) > maxCalendarNote {
			return domain.ErrInvalidCalendar
		}
		seen[day] = true
		out = append(out, CalendarDay{Day: day, IsHoliday: d.IsHoliday, Note: d.Note})
	}
	if len(out) == 0 {
		return nil
	}
	return s.Store.UpsertDays(ctx, out)
}

// jstDay は、その日の日本時間の0時にそろえる。
func jstDay(t time.Time) time.Time {
	y, m, d := t.In(domain.JST).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, domain.JST)
}
