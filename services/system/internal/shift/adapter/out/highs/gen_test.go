package highs

import (
	"github.com/fumikun/hr/services/system/internal/shift/domain"
)

// 比較用の入力の生成。node-compare（scratchpad の TypeScript 版 gen.ts）と同じ手順・同じ乱数で作る。
// 入力そのものは置かず、同じ種からここで作り直す（JSON は数 MB になるため）。

type genCase struct {
	Name    string
	Kind    string
	Seed    uint32
	Balance bool
	Locked  int
	Scoped  bool
}

var genCases = []genCase{
	{"small-1", "small", 101, false, 0, false},
	{"small-2", "small", 102, true, 0, false},
	{"small-3", "small", 103, false, 2, false},
	{"small-4", "small", 104, false, 0, true},
	{"small-5", "small", 105, true, 1, true},
	{"medium-1", "medium", 106, false, 0, false},
	{"medium-2", "medium", 107, true, 0, true},
	{"big-1", "big", 108, false, 15, false},
}

// rng は mulberry32（TypeScript 版と同じ。32 ビットの計算）
type rng struct{ s uint32 }

func (r *rng) next() float64 {
	r.s += 0x6d2b79f5
	t := r.s
	t = (t ^ (t >> 15)) * (t | 1)
	t ^= t + (t^(t>>7))*(t|61)
	return float64(t^(t>>14)) / 4294967296
}

const (
	genT0  int64 = 1_797_000_000_000
	genDay int64 = 86_400_000
	genMin int64 = 60_000
)

// genOut は生成した入力（Scoped なら部門ごとの実行の形に絞ってある）
type genOut struct {
	input        domain.SolveInput
	options      domain.SolveOptions
	assignments  []domain.Pair
	departmentID int
}

func generateCase(c genCase) genOut {
	R := &rng{s: c.Seed}
	ri := func(lo, hi int) int { return int(R.next()*float64(hi-lo+1)) + lo }
	type cfg struct{ depts, days, posts, avs, assigns int }
	var k cfg
	switch c.Kind {
	case "small":
		k = cfg{depts: 1, days: 2, posts: 2, avs: 4, assigns: 5}
	case "medium":
		k = cfg{depts: 3, days: 3, posts: 4, avs: 5, assigns: 12}
	default:
		k = cfg{depts: 12, days: 5, posts: 12, avs: 4, assigns: 0}
	}
	var nUsers int
	switch c.Kind {
	case "big":
		nUsers = 187
	case "medium":
		nUsers = ri(28, 32)
	default:
		nUsers = ri(6, 8)
	}
	var nSlots int
	switch c.Kind {
	case "big":
		nSlots = 146
	case "medium":
		nSlots = ri(36, 44)
	default:
		nSlots = ri(8, 14)
	}
	D := k.depts

	var posts []domain.PostScope
	for p := 1; p <= k.posts; p++ {
		dept := 1
		switch c.Kind {
		case "big":
			dept = p
		case "medium":
			dept = ((p - 1) % D) + 1
		}
		restricted := R.next() < 0.2
		var members []int
		for u := 1; u <= nUsers; u++ {
			if R.next() < 0.3 {
				members = append(members, u)
			}
		}
		var shared []int
		if R.next() < 0.25 {
			o := ri(1, D)
			if o != dept {
				shared = append(shared, o)
			}
		}
		posts = append(posts, domain.PostScope{ID: p, DepartmentID: dept, Restricted: restricted, MemberIDs: members, SharedDepartmentIDs: shared})
	}

	var users []domain.SolveUser
	for u := 1; u <= nUsers; u++ {
		first := ri(1, D)
		depts := []int{first}
		if D > 1 && R.next() < 0.3 {
			second := ri(1, D)
			if second != first {
				depts = append(depts, second)
			}
		}
		var target, maxM *int
		if R.next() < 0.7 {
			v := ri(2, 12) * 30
			target = &v
		}
		if R.next() < 0.3 {
			v := ri(4, 10) * 30
			maxM = &v
		}
		users = append(users, domain.SolveUser{ID: u, TargetMinutes: target, MaxMinutes: maxM, DepartmentIDs: depts})
	}

	var slots []domain.SolveSlot
	for s := 1; s <= nSlots; s++ {
		post := posts[ri(0, k.posts-1)]
		day := ri(0, k.days-1)
		startMin := 540 + 30*ri(0, 20)
		durMin := 30 * ri(1, 6)
		minP := ri(0, 2)
		maxP := minP + ri(1, 3)
		start := genT0 + int64(day)*genDay + int64(startMin)*genMin
		slots = append(slots, domain.SolveSlot{ID: s, DepartmentID: post.DepartmentID, PostID: post.ID,
			Start: start, End: start + int64(durMin)*genMin, MinPeople: minP, MaxPeople: maxP})
	}

	var avs []domain.SolveAvailability
	for _, u := range users {
		n := ri(0, k.avs)
		for j := 0; j < n; j++ {
			roll := R.next()
			typ := "ok"
			switch {
			case roll < 0.3:
				typ = "ng"
			case roll < 0.6:
				typ = "want"
			}
			day := ri(0, k.days-1)
			startMin := 540 + 30*ri(0, 20)
			var durMin int
			var dept *int
			if typ == "ng" {
				durMin = 60 * ri(1, 4)
			} else {
				durMin = 30 * ri(1, 6)
				d := u.DepartmentIDs[int(R.next()*float64(len(u.DepartmentIDs)))]
				dept = &d
			}
			start := genT0 + int64(day)*genDay + int64(startMin)*genMin
			avs = append(avs, domain.SolveAvailability{UserID: u.ID, Type: typ, DepartmentID: dept,
				Start: start, End: start + int64(durMin)*genMin})
		}
	}

	var locked []domain.Pair
	for j := 0; j < c.Locked; j++ {
		locked = append(locked, domain.Pair{UserID: ri(1, nUsers), SlotID: ri(1, nSlots)})
	}

	full := domain.SolveInput{Users: users, Posts: posts, Slots: slots, Availabilities: avs, Locked: locked}
	departmentID := ri(1, D)
	var assignments []domain.Pair
	n := 0
	if c.Scoped {
		n = k.assigns
	}
	for j := 0; j < n; j++ {
		assignments = append(assignments, domain.Pair{UserID: ri(1, nUsers), SlotID: ri(1, nSlots)})
	}
	in := full
	if c.Scoped {
		in = domain.ScopeToDepartment(full, assignments, departmentID)
	}
	return genOut{input: in, options: domain.SolveOptions{TimeLimitSeconds: 60, BalanceHours: c.Balance}, assignments: assignments, departmentID: departmentID}
}
