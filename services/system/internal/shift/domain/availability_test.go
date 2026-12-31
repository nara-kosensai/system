package domain

import (
	"reflect"
	"testing"
	"time"
)

// 旧 Hono の server/src/availability/rules.test.ts の写し
func at(hm string) time.Time {
	t, err := time.Parse(time.RFC3339, "2026-11-01T"+hm+":00+09:00")
	if err != nil {
		panic(err)
	}
	return t
}

func ent(typ Type, dept *int, a, b string) Entry {
	return Entry{Type: typ, DepartmentID: dept, StartsAt: at(a), EndsAt: at(b)}
}

func dp(id int) *int { return &id }

func reasonsOf(entries []Entry, depts ...int) []string {
	if depts == nil {
		depts = []int{1, 2}
	}
	var out []string
	for _, e := range ValidateEntries(entries, depts) {
		out = append(out, e.Reason)
	}
	return out
}

func TestIsPeriodOpen(t *testing.T) {
	opens, closes := at("09:00"), at("17:00")
	cases := []struct {
		name string
		p    Period
		now  string
		want bool
	}{
		{"開始ちょうどは受付中", Period{OpensAt: &opens, ClosesAt: &closes}, "09:00", true},
		{"開始の1分前は受付外", Period{OpensAt: &opens, ClosesAt: &closes}, "08:59", false},
		{"締切ちょうどは受付外", Period{OpensAt: &opens, ClosesAt: &closes}, "17:00", false},
		{"開始が未設定なら受付外", Period{ClosesAt: &closes}, "10:00", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := IsPeriodOpen(c.p, at(c.now)); got != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestValidateEntries(t *testing.T) {
	cases := []struct {
		name    string
		entries []Entry
		want    []string
	}{
		{"ng が want と別部門で重なっても正しい", []Entry{
			ent(NG, nil, "09:00", "10:00"), ent(Want, dp(1), "09:30", "11:00"), ent(OK, dp(2), "09:30", "10:30"),
		}, nil},
		{"5分単位でない", []Entry{ent(NG, nil, "09:03", "10:00")}, []string{"not_5_minute"}},
		{"終了が開始と同じ", []Entry{ent(NG, nil, "10:00", "10:00")}, []string{"end_before_start"}},
		{"ng に部門がある", []Entry{ent(NG, dp(1), "09:00", "10:00")}, []string{"ng_must_be_global"}},
		{"want に部門がない", []Entry{ent(Want, nil, "09:00", "10:00")}, []string{"department_required"}},
		{"担当でない部門", []Entry{ent(OK, dp(3), "09:00", "10:00")}, []string{"department_not_assigned"}},
		{"同じ区分の ng が重なる", []Entry{ent(NG, nil, "09:00", "10:00"), ent(NG, nil, "09:55", "11:00")}, []string{"overlap"}},
		{"同じ部門の want と ok が重なる", []Entry{ent(Want, dp(1), "09:00", "10:00"), ent(OK, dp(1), "09:30", "11:00")}, []string{"overlap"}},
		{"隣り合うだけなら重ならない", []Entry{ent(Want, dp(1), "09:00", "10:00"), ent(OK, dp(1), "10:00", "11:00")}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := reasonsOf(c.entries)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}
