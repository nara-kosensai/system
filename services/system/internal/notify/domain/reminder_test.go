package domain

import (
	"reflect"
	"testing"
	"time"
)

// 督促の日（12-FR-20）: 締切の7日前・前日・超過の翌朝に、その日だけ送る。
func TestReminderKindsOn(t *testing.T) {
	due := time.Date(2026, 12, 25, 23, 59, 0, 0, JST)
	day := func(d int) time.Time { return time.Date(2026, 12, d, 8, 0, 0, 0, JST) }
	cases := []struct {
		name string
		now  time.Time
		want []string
	}{
		{"7日前", day(18), []string{ReminderWeekBefore}},
		{"前日", day(24), []string{ReminderDayBefore}},
		{"超過の翌朝", day(26), []string{ReminderOverdue}},
		{"締切の当日", day(25), nil},
		{"6日前", day(19), nil},
		{"2日後の超過", day(27), nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ReminderKindsOn(due, c.now); !reflect.DeepEqual(got, c.want) {
				t.Errorf("ReminderKindsOn = %v, want %v", got, c.want)
			}
		})
	}
}

// 日本時間の日付で数える（UTC の 23 時は翌日の朝）。
func TestReminderKindsOnUsesJST(t *testing.T) {
	due := time.Date(2026, 12, 25, 23, 59, 0, 0, JST)
	// 日本時間 12/18 8:00 は UTC 12/17 23:00
	now := time.Date(2026, 12, 17, 23, 0, 0, 0, time.UTC)
	if got := ReminderKindsOn(due, now); !reflect.DeepEqual(got, []string{ReminderWeekBefore}) {
		t.Errorf("got %v", got)
	}
}

// 対象の内容（SPEC-12 12-FR-30・10-FR-75）: 種類ごとに必要な項目が要る。
func TestCheckTarget(t *testing.T) {
	if err := CheckTarget(Target{Kind: TargetOrganizationRole, Role: "cook"}); err != ErrInvalidAnnouncement {
		t.Errorf("organization role without organization: %v", err)
	}
	if err := CheckTarget(Target{Kind: TargetParticipationKind, ParticipationKind: "shop"}); err != nil {
		t.Errorf("valid kind: %v", err)
	}
	if err := CheckTarget(Target{Kind: "everyone"}); err != ErrInvalidAnnouncement {
		t.Errorf("unknown kind: %v", err)
	}
}
