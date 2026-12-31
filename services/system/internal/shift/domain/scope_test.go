package domain

import (
	"reflect"
	"testing"
	"time"
)

// 旧 Hono の server/src/scope/resolve.test.ts の写し
var eventDays = []string{"2026-11-07", "2026-11-08"}

func tm(s string) *time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return &t
}

func scopeCtx(scopes []ScopeSetting, global *Period) ScopeContext {
	g := Period{OpensAt: tm("2026-10-12T00:00:00Z"), ClosesAt: tm("2026-10-19T00:00:00Z")}
	if global != nil {
		g = *global
	}
	return ScopeContext{Global: g, EventDays: eventDays, Scopes: scopes}
}

func sc(t ScopeType, id int, opens, closes *time.Time, days []string) ScopeSetting {
	return ScopeSetting{Type: t, ID: id, OpensAt: opens, ClosesAt: closes, Days: days}
}

func intp(i int) *int { return &i }

func TestJSTDay(t *testing.T) {
	cases := map[string]string{
		"2026-11-06T15:00:00Z": "2026-11-07", // 日本時間 0:00
		"2026-11-06T14:59:00Z": "2026-11-06",
	}
	for in, want := range cases {
		ti, _ := time.Parse(time.RFC3339, in)
		if got := JSTDay(ti); got != want {
			t.Errorf("JSTDay(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestResolveScope(t *testing.T) {
	t.Run("全体の期間と、イベントの全日程に従う", func(t *testing.T) {
		r := ResolveScope(scopeCtx(nil, nil), 1, intp(10))
		if r.PeriodFrom != LevelGlobal || r.DaysFrom != LevelGlobal || !reflect.DeepEqual(r.Days, eventDays) {
			t.Errorf("got %+v", r)
		}
		if !r.ClosesAt.Equal(*tm("2026-10-19T00:00:00Z")) {
			t.Errorf("closes = %v", r.ClosesAt)
		}
	})
	t.Run("持ち場 → 部門 → 全体の順", func(t *testing.T) {
		scopes := []ScopeSetting{
			sc(ScopeDepartment, 1, tm("2026-10-13T00:00:00Z"), tm("2026-10-20T00:00:00Z"), nil),
			sc(ScopePost, 10, tm("2026-10-14T00:00:00Z"), tm("2026-10-25T00:00:00Z"), nil),
		}
		c := scopeCtx(scopes, nil)
		if r := ResolveScope(c, 1, intp(10)); r.PeriodFrom != LevelPost || !r.ClosesAt.Equal(*tm("2026-10-25T00:00:00Z")) {
			t.Errorf("post: %+v", r)
		}
		if r := ResolveScope(c, 1, intp(11)); r.PeriodFrom != LevelDepartment || !r.ClosesAt.Equal(*tm("2026-10-20T00:00:00Z")) {
			t.Errorf("department: %+v", r)
		}
		if r := ResolveScope(c, 2, intp(20)); r.PeriodFrom != LevelGlobal {
			t.Errorf("global: %+v", r)
		}
	})
	t.Run("期間と日程は別々に引き継ぐ", func(t *testing.T) {
		c := scopeCtx([]ScopeSetting{sc(ScopePost, 10, nil, nil, []string{"2026-11-08"})}, nil)
		r := ResolveScope(c, 1, intp(10))
		if r.PeriodFrom != LevelGlobal || r.DaysFrom != LevelPost || !reflect.DeepEqual(r.Days, []string{"2026-11-08"}) {
			t.Errorf("got %+v", r)
		}
	})
	t.Run("イベントの日程から外れた日は無視する", func(t *testing.T) {
		c := scopeCtx([]ScopeSetting{sc(ScopeDepartment, 1, nil, nil, []string{"2026-11-08", "2026-12-01"})}, nil)
		if r := ResolveScope(c, 1, nil); !reflect.DeepEqual(r.Days, []string{"2026-11-08"}) {
			t.Errorf("days = %v", r.Days)
		}
	})
}

func TestIsOpenAt(t *testing.T) {
	p := Period{OpensAt: tm("2026-10-12T00:00:00Z"), ClosesAt: tm("2026-10-19T00:00:00Z")}
	cases := []struct {
		name string
		p    Period
		now  string
		want bool
	}{
		{"開始ちょうどは受付中", p, "2026-10-12T00:00:00Z", true},
		{"締切ちょうどは受付外", p, "2026-10-19T00:00:00Z", false},
		{"開始が未設定なら受付外", Period{ClosesAt: p.ClosesAt}, "2026-10-13T00:00:00Z", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := IsOpenAt(c.p, *tm(c.now)); got != c.want {
				t.Errorf("got %v", got)
			}
		})
	}
}

func TestIsSlotTargeted(t *testing.T) {
	c := scopeCtx([]ScopeSetting{sc(ScopePost, 10, nil, nil, []string{"2026-11-07"})}, nil)
	cases := []struct {
		iso    string
		postID int
		want   bool
	}{
		{"2026-11-07T01:00:00Z", 10, true},
		{"2026-11-08T01:00:00Z", 10, false},
		{"2026-11-08T01:00:00Z", 11, true}, // 他の持ち場は全日程
	}
	for _, x := range cases {
		if got := IsSlotTargeted(c, 1, x.postID, *tm(x.iso)); got != x.want {
			t.Errorf("%s post %d = %v, want %v", x.iso, x.postID, got, x.want)
		}
	}
}

func TestDepartmentWindows(t *testing.T) {
	now := *tm("2026-10-15T00:00:00Z")
	posts := []PostScope{
		{ID: 10, DepartmentID: 1, Restricted: false},
		{ID: 11, DepartmentID: 1, Restricted: true, MemberIDs: []int{99}},
	}
	lateGlobal := Period{OpensAt: tm("2026-10-01T00:00:00Z"), ClosesAt: tm("2026-10-10T00:00:00Z")}

	t.Run("受付中の持ち場が1つでもあれば部門は受付中（延長された持ち場）", func(t *testing.T) {
		c := scopeCtx([]ScopeSetting{sc(ScopePost, 10, tm("2026-10-12T00:00:00Z"), tm("2026-10-30T00:00:00Z"), nil)}, &lateGlobal)
		w := DepartmentWindows(c, []int{1}, posts, 5, now)[0]
		if !w.Open || !w.ClosesAt.Equal(*tm("2026-10-30T00:00:00Z")) {
			t.Errorf("got %+v", w)
		}
	})
	t.Run("合同の持ち場は、合同の部門の受付を持ち場の設定で決める", func(t *testing.T) {
		c := scopeCtx([]ScopeSetting{sc(ScopePost, 10, tm("2026-10-12T00:00:00Z"), tm("2026-10-30T00:00:00Z"), []string{"2026-11-08"})}, &lateGlobal)
		joint := []PostScope{{ID: 10, DepartmentID: 1, SharedDepartmentIDs: []int{2}}}
		w := DepartmentWindows(c, []int{2}, joint, 5, now)[0]
		if !w.Open || !reflect.DeepEqual(w.Days, []string{"2026-11-08"}) {
			t.Errorf("joint: %+v", w)
		}
		if DepartmentWindows(c, []int{2}, posts, 5, now)[0].Open {
			t.Errorf("合同でなければ閉じている")
		}
	})
	t.Run("限定の持ち場は、メンバーでなければ見ない", func(t *testing.T) {
		c := scopeCtx([]ScopeSetting{sc(ScopePost, 11, tm("2026-10-12T00:00:00Z"), tm("2026-10-30T00:00:00Z"), nil)}, &lateGlobal)
		if DepartmentWindows(c, []int{1}, posts, 5, now)[0].Open {
			t.Errorf("非メンバーが受付中になった")
		}
		if !DepartmentWindows(c, []int{1}, posts, 99, now)[0].Open {
			t.Errorf("メンバーが受付中にならない")
		}
	})
	t.Run("締切がいちばん早いものを見せ、対象日は和集合", func(t *testing.T) {
		c := scopeCtx([]ScopeSetting{
			sc(ScopePost, 10, tm("2026-10-12T00:00:00Z"), tm("2026-10-18T00:00:00Z"), []string{"2026-11-07"}),
			sc(ScopePost, 11, nil, nil, []string{"2026-11-08"}),
		}, nil)
		w := DepartmentWindows(c, []int{1}, posts, 99, now)[0]
		if !w.Open || !w.ClosesAt.Equal(*tm("2026-10-18T00:00:00Z")) || !reflect.DeepEqual(w.Days, eventDays) {
			t.Errorf("got %+v", w)
		}
	})
	t.Run("持ち場がない部門は部門の設定で決める", func(t *testing.T) {
		w := DepartmentWindows(scopeCtx(nil, nil), []int{7}, nil, 5, now)[0]
		if w.DepartmentID != 7 || !w.Open || !reflect.DeepEqual(w.Days, eventDays) {
			t.Errorf("got %+v", w)
		}
	})
}

func TestHeadline(t *testing.T) {
	now := *tm("2026-10-15T00:00:00Z")
	closing := func(id int, opens, closes string) DepartmentWindow {
		w := DepartmentWindow{DepartmentID: id, Open: opens <= "2026-10-15" && closes > "2026-10-15"}
		if opens != "" {
			w.OpensAt = tm(opens)
		}
		if closes != "" {
			w.ClosesAt = tm(closes)
		}
		return w
	}
	open1 := closing(1, "2026-10-12T00:00:00Z", "2026-10-30T00:00:00Z")
	open2 := closing(2, "2026-10-12T00:00:00Z", "2026-10-20T00:00:00Z")
	later := closing(3, "2026-10-20T00:00:00Z", "2026-10-30T00:00:00Z")
	past := closing(4, "2026-09-01T00:00:00Z", "2026-10-01T00:00:00Z")
	cases := []struct {
		name string
		ws   []DepartmentWindow
		want Period
	}{
		{"受付中ならいちばん早く締まるもの", []DepartmentWindow{open1, open2}, Period{OpensAt: open2.OpensAt, ClosesAt: open2.ClosesAt}},
		{"受付中がなければ次に始まるもの", []DepartmentWindow{later, past}, Period{OpensAt: later.OpensAt, ClosesAt: later.ClosesAt}},
		{"どれも終わっていれば最後に締まったもの", []DepartmentWindow{past, {DepartmentID: 5, OpensAt: tm("2026-08-01T00:00:00Z"), ClosesAt: tm("2026-09-30T00:00:00Z")}}, Period{OpensAt: tm("2026-09-01T00:00:00Z"), ClosesAt: tm("2026-10-01T00:00:00Z")}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Headline(c.ws, now)
			if !samePeriod(got, c.want) {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func samePeriod(a, b Period) bool {
	eq := func(x, y *time.Time) bool {
		if x == nil || y == nil {
			return x == y
		}
		return x.Equal(*y)
	}
	return eq(a.OpensAt, b.OpensAt) && eq(a.ClosesAt, b.ClosesAt)
}
