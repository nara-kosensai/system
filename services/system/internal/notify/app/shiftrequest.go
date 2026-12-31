package app

import (
	"context"
	"sort"
	"time"

	"github.com/fumikun/hr/services/system/internal/notify/domain"
)

// ShiftRequestReminder は、希望をまだ出していない人の受信箱に知らせを入れる（SPEC-22 22-FR-54）。
type ShiftRequestReminder struct {
	Svc    *Service
	People LegacyPeople
}

// RemindAvailability は旧 users.id ごとの締切を受け取り、届けた人数を返す。
func (r ShiftRequestReminder) RemindAvailability(ctx context.Context, closesAt map[int]*time.Time) (int, error) {
	ids := make([]int32, 0, len(closesAt))
	for id := range closesAt {
		ids = append(ids, int32(id)) // #nosec G115 -- 旧 users.id は integer の列
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	people, err := r.People.PeopleByLegacyID(ctx, ids)
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, id := range ids {
		person, ok := people[id]
		if !ok {
			continue
		}
		due := closesAt[int(id)]
		body := ""
		if due != nil {
			body = "締切：" + due.In(domain.JST).Format("1/2 15:04")
		}
		if _, err := r.Svc.Add(ctx, NewItem{
			PersonID: person,
			Kind:     domain.KindNotice,
			Title:    "シフトの希望が未提出",
			Body:     body,
			Link:     "/staff/shifts/requests",
			DueAt:    due,
			Source:   "shift",
		}); err != nil {
			return 0, err
		}
		sent++
	}
	return sent, nil
}
