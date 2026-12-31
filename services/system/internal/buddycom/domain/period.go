package domain

import "time"

// Period は配布の期間。開始・終了は両方あるか、両方 nil（未設定）。
type Period struct {
	OpensAt  *time.Time
	ClosesAt *time.Time
}

// Has は、開始・終了のどちらかでも設定があるか（旧 hasPeriod）。
func (p Period) Has() bool { return p.OpensAt != nil || p.ClosesAt != nil }

// Resolved は部門の設定（あれば）か、全体の設定を使った期間。From はどちらから来たか。
type Resolved struct {
	Period
	From string // department | global
}

// ResolvePeriod は部門の設定があればそれを、なければ全体の設定を使う。
func ResolvePeriod(global Period, dept *Period) Resolved {
	if dept != nil && dept.Has() {
		return Resolved{Period: Period{OpensAt: dept.OpensAt, ClosesAt: dept.ClosesAt}, From: "department"}
	}
	return Resolved{Period: global, From: "global"}
}

// State は期間の今の状態。
type State string

const (
	StateUnset  State = "unset"
	StateBefore State = "before"
	StateOpen   State = "open"
	StateClosed State = "closed"
)

// StateAt は期間の状態。開始・終了が未設定なら unset。
func StateAt(p Period, now time.Time) State {
	if p.OpensAt == nil || p.ClosesAt == nil {
		return StateUnset
	}
	if IsOpenAt(p, now) {
		return StateOpen
	}
	if now.Before(*p.OpensAt) {
		return StateBefore
	}
	return StateClosed
}

// IsOpenAt は配布中か。開始を含み、締切は含まない。
func IsOpenAt(p Period, now time.Time) bool {
	if p.OpensAt == nil || p.ClosesAt == nil {
		return false
	}
	return !p.OpensAt.After(now) && now.Before(*p.ClosesAt)
}

// Distribution は配布中か。複数の部門に所属する人は、どれか1つが配布中なら見られる。
// 部門に所属していない人は全体の期間に従う。ClosesAt は配布中の期間のうち最も遅い終了。
func Distribution(global Period, depts map[int]Period, deptIDs []int, now time.Time) (bool, *time.Time) {
	var periods []Resolved
	if len(deptIDs) == 0 {
		periods = []Resolved{ResolvePeriod(global, nil)}
	}
	for _, id := range deptIDs {
		if d, ok := depts[id]; ok {
			periods = append(periods, ResolvePeriod(global, &d))
		} else {
			periods = append(periods, ResolvePeriod(global, nil))
		}
	}
	var closes *time.Time
	open := false
	for _, p := range periods {
		if !IsOpenAt(p.Period, now) {
			continue
		}
		if !open || p.ClosesAt.After(*closes) || p.ClosesAt.Equal(*closes) {
			closes = p.ClosesAt
		}
		open = true
	}
	return open, closes
}
