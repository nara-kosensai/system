package app

import (
	"context"
	"testing"
	"time"

	"github.com/fumikun/hr/services/system/internal/notify/domain"
)

type memCalendar struct{ days map[time.Time]CalendarDay }

func (m *memCalendar) ListDays(_ context.Context, from, to time.Time) ([]CalendarDay, error) {
	var out []CalendarDay
	for _, d := range m.days {
		if !d.Day.Before(from) && d.Day.Before(to) {
			out = append(out, d)
		}
	}
	return out, nil
}

func (m *memCalendar) UpsertDays(_ context.Context, days []CalendarDay) error {
	for _, d := range days {
		m.days[d.Day] = d
	}
	return nil
}

// 休業日の表（12-FR-22）: 同じ日の二重・長すぎる備考・逆の期間は不正。書いたら同じ日は上書き。
func TestCalendarSetAndList(t *testing.T) {
	store := &memCalendar{days: map[time.Time]CalendarDay{}}
	svc := &CalendarService{Store: store}
	ctx := context.Background()
	day := time.Date(2026, 12, 23, 0, 0, 0, 0, domain.JST)

	if err := svc.Set(ctx, []CalendarDay{{Day: day, IsHoliday: true, Note: "学校の休業日"}, {Day: day, IsHoliday: false}}); err != domain.ErrInvalidCalendar {
		t.Fatalf("duplicate day: err = %v", err)
	}
	long := make([]rune, maxCalendarNote+1)
	for i := range long {
		long[i] = 'a'
	}
	if err := svc.Set(ctx, []CalendarDay{{Day: day, Note: string(long)}}); err != domain.ErrInvalidCalendar {
		t.Fatalf("long note: err = %v", err)
	}
	if err := svc.Set(ctx, []CalendarDay{{Day: day, IsHoliday: true, Note: "学校の休業日"}}); err != nil {
		t.Fatal(err)
	}
	// 同じ日は上書き（営業日に戻す）
	if err := svc.Set(ctx, []CalendarDay{{Day: day.Add(10 * time.Hour), IsHoliday: false}}); err != nil {
		t.Fatal(err)
	}
	got, err := svc.List(ctx, day, day.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].IsHoliday {
		t.Fatalf("List = %+v, want the day reopened", got)
	}
	if _, err := svc.List(ctx, day, day); err != domain.ErrInvalidCalendar {
		t.Errorf("empty range: err = %v", err)
	}
}
