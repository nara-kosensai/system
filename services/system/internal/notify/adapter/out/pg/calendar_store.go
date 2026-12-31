package pg

import (
	"context"
	"time"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/notify/app"
	"github.com/fumikun/hr/services/system/internal/notify/domain"
)

// CalendarStore は休業日の読み出し（12-FR-22）。
type CalendarStore struct{ R *tx.PgxRunner }

// NewCalendarStore は CalendarStore を作る。
func NewCalendarStore(r *tx.PgxRunner) *CalendarStore { return &CalendarStore{R: r} }

// ClosedDays は、[from, to) の範囲の休業日（祝日・学校の休業日）を返す。
func (s *CalendarStore) ClosedDays(ctx context.Context, from, to time.Time) ([]time.Time, error) {
	rows, err := s.R.Querier(ctx).Query(ctx, `SELECT day FROM business_calendar WHERE is_holiday AND day >= $1 AND day < $2 ORDER BY day`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []time.Time
	for rows.Next() {
		var d time.Time
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ListDays は [from, to) の行を、日付の順に返す（日本時間の日付）。
func (s *CalendarStore) ListDays(ctx context.Context, from, to time.Time) ([]app.CalendarDay, error) {
	rows, err := s.R.Querier(ctx).Query(ctx, `SELECT day, is_holiday, note FROM business_calendar WHERE day >= $1 AND day < $2 ORDER BY day`,
		from.Format("2006-01-02"), to.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []app.CalendarDay
	for rows.Next() {
		var d app.CalendarDay
		var day time.Time
		if err := rows.Scan(&day, &d.IsHoliday, &d.Note); err != nil {
			return nil, err
		}
		d.Day = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, domain.JST)
		out = append(out, d)
	}
	return out, rows.Err()
}

// UpsertDays は行を書く。同じ日は上書きする。
func (s *CalendarStore) UpsertDays(ctx context.Context, days []app.CalendarDay) error {
	for _, d := range days {
		if _, err := s.R.Querier(ctx).Exec(ctx, `INSERT INTO business_calendar (day, is_holiday, note) VALUES ($1, $2, $3)
ON CONFLICT (day) DO UPDATE SET is_holiday = EXCLUDED.is_holiday, note = EXCLUDED.note`,
			d.Day.Format("2006-01-02"), d.IsHoliday, d.Note); err != nil {
			return err
		}
	}
	return nil
}
