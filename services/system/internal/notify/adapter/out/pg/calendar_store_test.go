package pg_test

import (
	"context"
	"testing"
	"time"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/notify/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/notify/app"
)

// 休業日の読み出し（12-FR-22）: 休業（is_holiday）の日だけ、範囲の中で返す。
func TestCalendarClosedDays(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO business_calendar (day, is_holiday, note) VALUES
('2026-12-23', true, '学校の休業日'), ('2026-12-24', false, '営業'), ('2027-01-01', true, '元日')`); err != nil {
		t.Fatal(err)
	}
	s := pg.NewCalendarStore(tx.NewRunner(pool))
	got, err := s.ClosedDays(ctx, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Format("2006-01-02") != "2026-12-23" {
		t.Fatalf("ClosedDays = %v, want only 2026-12-23", got)
	}
}

// 休業日の表の読み書き（12-FR-22）: 書いた行は期間で読め、休業日だけが営業判定の休業になる。
func TestCalendarUpsertAndList(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	s := pg.NewCalendarStore(tx.NewRunner(pool))
	jst := time.FixedZone("JST", 9*3600)
	day := time.Date(2026, 12, 25, 0, 0, 0, 0, jst)
	if err := s.UpsertDays(ctx, []app.CalendarDay{{Day: day, IsHoliday: true, Note: "祝日"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertDays(ctx, []app.CalendarDay{{Day: day, IsHoliday: false, Note: "営業"}}); err != nil {
		t.Fatal(err)
	}
	got, err := s.ListDays(ctx, day, day.AddDate(0, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].IsHoliday || got[0].Note != "営業" || got[0].Day.Format("2006-01-02") != "2026-12-25" {
		t.Fatalf("ListDays = %+v", got)
	}
	closed, err := s.ClosedDays(ctx, day, day.AddDate(0, 0, 1))
	if err != nil || len(closed) != 0 {
		t.Fatalf("ClosedDays after reopening = %v, %v", closed, err)
	}
}
