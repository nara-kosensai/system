package domain

import (
	"sort"
	"time"
)

// jstOffset は日本時間（UTC+9）。対象日の判定に使う。
const jstOffset = 9 * time.Hour

// JSTDay は日本時間での日付（YYYY-MM-DD）。枠がどの日のものかの判定に使う。
func JSTDay(t time.Time) string { return t.Add(jstOffset).UTC().Format("2006-01-02") }

// ScopeType は個別設定の対象。
type ScopeType string

const (
	ScopeDepartment ScopeType = "department"
	ScopePost       ScopeType = "post"
)

// ScopeLevel は設定をどの段から採ったか（持ち場 → 部門 → 全体）。
type ScopeLevel string

const (
	LevelGlobal     ScopeLevel = "global"
	LevelDepartment ScopeLevel = "department"
	LevelPost       ScopeLevel = "post"
)

// ScopeSetting は部門・持ち場ごとの個別設定。nil の項目は「ひとつ上の設定を引き継ぐ」。
type ScopeSetting struct {
	Type     ScopeType
	ID       int
	OpensAt  *time.Time
	ClosesAt *time.Time
	// Days は調整の対象にする日（YYYY-MM-DD）。nil ならイベントの全日程
	Days []string
}

// ScopeContext は受付期間・対象日の判断に要る設定。
type ScopeContext struct {
	// Global は全体の受付期間
	Global Period
	// EventDays はイベントの日程（調整の対象にできる日）
	EventDays []string
	Scopes    []ScopeSetting
}

// Resolved は持ち場（または部門）に実際に効く設定。
type Resolved struct {
	OpensAt    *time.Time
	ClosesAt   *time.Time
	Days       []string
	PeriodFrom ScopeLevel
	DaysFrom   ScopeLevel
}

func hasPeriod(s *ScopeSetting) bool {
	return s != nil && (s.OpensAt != nil || s.ClosesAt != nil)
}

// find は type と id の設定を返す。なければ nil。
func (c ScopeContext) find(t ScopeType, id int) *ScopeSetting {
	for i := range c.Scopes {
		if c.Scopes[i].Type == t && c.Scopes[i].ID == id {
			return &c.Scopes[i]
		}
	}
	return nil
}

// ResolveScope は持ち場 → 部門 → 全体の順に、最初に設定のあるものを採る。postID が nil なら部門だけで決める。
func ResolveScope(c ScopeContext, departmentID int, postID *int) Resolved {
	dept := c.find(ScopeDepartment, departmentID)
	var post *ScopeSetting
	if postID != nil {
		post = c.find(ScopePost, *postID)
	}
	period := c.Global
	periodFrom := LevelGlobal
	if hasPeriod(dept) {
		period, periodFrom = Period{OpensAt: dept.OpensAt, ClosesAt: dept.ClosesAt}, LevelDepartment
	}
	if hasPeriod(post) {
		period, periodFrom = Period{OpensAt: post.OpensAt, ClosesAt: post.ClosesAt}, LevelPost
	}
	days := c.EventDays
	daysFrom := LevelGlobal
	if dept != nil && dept.Days != nil {
		days, daysFrom = dept.Days, LevelDepartment
	}
	if post != nil && post.Days != nil {
		days, daysFrom = post.Days, LevelPost
	}
	// イベントの日程から外れた日は対象にしない
	out := []string{}
	for _, d := range days {
		if contains(c.EventDays, d) {
			out = append(out, d)
		}
	}
	sort.Strings(out)
	return Resolved{OpensAt: period.OpensAt, ClosesAt: period.ClosesAt, Days: out, PeriodFrom: periodFrom, DaysFrom: daysFrom}
}

// IsOpenAt は受付中か。開始・締切のどちらかが nil なら受付していない扱い。締切は含まない。
func IsOpenAt(p Period, now time.Time) bool {
	if p.OpensAt == nil || p.ClosesAt == nil {
		return false
	}
	return !p.OpensAt.After(now) && now.Before(*p.ClosesAt)
}

// IsSlotTargeted は、その枠の日が、枠の持ち場で調整の対象になっているか。
func IsSlotTargeted(c ScopeContext, departmentID, postID int, startsAt time.Time) bool {
	return contains(ResolveScope(c, departmentID, &postID).Days, JSTDay(startsAt))
}

// PostScope は部門の受付を決める持ち場の情報。
type PostScope struct {
	ID                  int
	DepartmentID        int
	Restricted          bool
	MemberIDs           []int
	SharedDepartmentIDs []int
}

// DepartmentWindow は本人が希望を入れる部門ごとの、受付状況と対象日。
type DepartmentWindow struct {
	DepartmentID int
	// Open は、本人が入れる持ち場のどれかが受付中か
	Open     bool
	OpensAt  *time.Time
	ClosesAt *time.Time
	// Days は本人が入れる持ち場の対象日の合計
	Days []string
}

// DepartmentWindows は本人が希望を入れる部門ごとに、受付状況と対象日を返す。
// 希望（入りたい／入れる）は部門ごとなので、部門の受付は「入れる持ち場のどれかが受付中」で判断する。
func DepartmentWindows(c ScopeContext, departmentIDs []int, posts []PostScope, userID int, now time.Time) []DepartmentWindow {
	out := make([]DepartmentWindow, 0, len(departmentIDs))
	for _, deptID := range departmentIDs {
		// 合同の持ち場は、合同の部門の希望としても受け付ける（期間・対象日は持ち場の設定に従う）
		var eligible []PostScope
		for _, p := range posts {
			if (p.DepartmentID == deptID || contains(p.SharedDepartmentIDs, deptID)) &&
				(!p.Restricted || contains(p.MemberIDs, userID)) {
				eligible = append(eligible, p)
			}
		}
		// 持ち場がない部門は、部門の設定で判断する
		var resolved []Resolved
		if len(eligible) > 0 {
			for _, p := range eligible {
				id := p.ID
				resolved = append(resolved, ResolveScope(c, p.DepartmentID, &id))
			}
		} else {
			resolved = []Resolved{ResolveScope(c, deptID, nil)}
		}
		var open []Resolved
		for _, r := range resolved {
			if IsOpenAt(Period{OpensAt: r.OpensAt, ClosesAt: r.ClosesAt}, now) {
				open = append(open, r)
			}
		}
		var shown Resolved
		switch {
		case len(open) > 0:
			shown = open[0]
			for _, r := range open[1:] {
				if !after(shown.ClosesAt, r.ClosesAt) {
					continue
				}
				shown = r
			}
		default:
			var upcoming []Resolved
			for _, r := range resolved {
				if r.OpensAt != nil && r.OpensAt.After(now) {
					upcoming = append(upcoming, r)
				}
			}
			if len(upcoming) > 0 {
				shown = upcoming[0]
				for _, r := range upcoming[1:] {
					if after(shown.OpensAt, r.OpensAt) {
						shown = r
					}
				}
			} else {
				shown = resolved[0]
				for _, r := range resolved[1:] {
					if millis(shown.ClosesAt) >= millis(r.ClosesAt) {
						continue
					}
					shown = r
				}
			}
		}
		var days []string
		for _, r := range resolved {
			days = append(days, r.Days...)
		}
		out = append(out, DepartmentWindow{
			DepartmentID: deptID,
			Open:         len(open) > 0,
			OpensAt:      shown.OpensAt,
			ClosesAt:     shown.ClosesAt,
			Days:         uniqueSorted(days),
		})
	}
	return out
}

// Headline は見出しに出す期間を返す。受付中の部門でいちばん早く締まるもの → 次に始まるもの → 最後に締まったもの。
func Headline(windows []DepartmentWindow, now time.Time) Period {
	var open []DepartmentWindow
	for _, w := range windows {
		if w.Open {
			open = append(open, w)
		}
	}
	if len(open) > 0 {
		w := open[0]
		for _, o := range open[1:] {
			if !after(w.ClosesAt, o.ClosesAt) {
				continue
			}
			w = o
		}
		return Period{OpensAt: w.OpensAt, ClosesAt: w.ClosesAt}
	}
	var upcoming []DepartmentWindow
	for _, w := range windows {
		if w.OpensAt != nil && w.OpensAt.After(now) {
			upcoming = append(upcoming, w)
		}
	}
	if len(upcoming) > 0 {
		w := upcoming[0]
		for _, u := range upcoming[1:] {
			if after(w.OpensAt, u.OpensAt) {
				w = u
			}
		}
		return Period{OpensAt: w.OpensAt, ClosesAt: w.ClosesAt}
	}
	// 最後に締まったもの。同じ締切なら先のもの（旧 Hono の reduce と同じ。締切のないものは 0 として比べる）
	var last *DepartmentWindow
	for i := range windows {
		w := &windows[i]
		if last == nil {
			// 先頭は、締切があるものだけ採る（旧 Hono と同じ）
			if millis(nil) >= millis(w.ClosesAt) {
				continue
			}
			last = w
			continue
		}
		if millis(last.ClosesAt) >= millis(w.ClosesAt) {
			continue
		}
		last = w
	}
	if last == nil {
		return Period{}
	}
	return Period{OpensAt: last.OpensAt, ClosesAt: last.ClosesAt}
}

// after は a が b より後の締切か（a が nil なら、締切のない扱いで 0 と比べる）。同じなら false。
func after(a, b *time.Time) bool { return millis(a) > millis(b) }

// millis は時刻のミリ秒。nil は 0（旧 Hono の ?.getTime() ?? 0 と同じ）。
func millis(t *time.Time) int64 {
	if t == nil {
		return 0
	}
	return t.UnixMilli()
}

func uniqueSorted(xs []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	sort.Strings(out)
	return out
}
