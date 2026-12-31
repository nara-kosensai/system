package highs

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/fumikun/hr/services/system/internal/shift/domain"
)

// solver.test.ts のケースを写す。HIGHS_PATH が無いときは飛ばす（scripts/build-highs.sh で作れる）

const hourMs = 3_600_000

// t は 2026-11-01 00:00（JST）から h 時間後のミリ秒（旧の試験の t と同じ）
func tm(h float64) int64 {
	base := time.Date(2026, 11, 1, 0, 0, 0, 0, time.FixedZone("JST", 9*3600)).UnixMilli()
	return base + int64(h*hourMs)
}

func user(id int, mods ...func(*domain.SolveUser)) domain.SolveUser {
	u := domain.SolveUser{ID: id, DepartmentIDs: []int{1}}
	for _, m := range mods {
		m(&u)
	}
	return u
}

func intp(v int) *int { return &v }

func slot(id int, a, b float64, mods ...func(*domain.SolveSlot)) domain.SolveSlot {
	s := domain.SolveSlot{ID: id, DepartmentID: 1, PostID: 1, Start: tm(a), End: tm(b), MinPeople: 1, MaxPeople: 2}
	for _, m := range mods {
		m(&s)
	}
	return s
}

func base(mods ...func(*domain.SolveInput)) domain.SolveInput {
	in := domain.SolveInput{
		Posts: []domain.PostScope{{ID: 1, DepartmentID: 1}},
	}
	for _, m := range mods {
		m(&in)
	}
	return in
}

func solverFor(t *testing.T) *Solver {
	t.Helper()
	path := os.Getenv("HIGHS_PATH")
	if path == "" {
		t.Skip("HIGHS_PATH が無いので HiGHS の試験を飛ばす（scripts/build-highs.sh で作れる）")
	}
	return &Solver{Path: path}
}

func solve(t *testing.T, in domain.SolveInput, o domain.SolveOptions) domain.SolveResult {
	t.Helper()
	r, err := solverFor(t).Solve(context.Background(), in, o)
	if err != nil {
		t.Fatalf("solve: %v", err)
	}
	return r
}

func pairs(r domain.SolveResult) []string {
	var out []string
	for _, a := range r.Assignments {
		out = append(out, fmt.Sprintf("%d:%d", a.UserID, a.SlotID))
	}
	sort.Strings(out)
	return out
}

func hoursOfUser(r domain.SolveResult, id int) int {
	n := 0
	for _, a := range r.Assignments {
		if a.UserID == id {
			n++
		}
	}
	return n
}

// withUsers などの小さな組み立て役
func users(us ...domain.SolveUser) func(*domain.SolveInput) {
	return func(in *domain.SolveInput) { in.Users = us }
}
func slots(ss ...domain.SolveSlot) func(*domain.SolveInput) {
	return func(in *domain.SolveInput) { in.Slots = ss }
}
func posts(ps ...domain.PostScope) func(*domain.SolveInput) {
	return func(in *domain.SolveInput) { in.Posts = ps }
}
func avail(as ...domain.SolveAvailability) func(*domain.SolveInput) {
	return func(in *domain.SolveInput) { in.Availabilities = as }
}
func locked(ps ...domain.Pair) func(*domain.SolveInput) {
	return func(in *domain.SolveInput) { in.Locked = ps }
}
func fixed(ss ...domain.SolveSlot) func(*domain.SolveInput) {
	return func(in *domain.SolveInput) { in.FixedSlots = ss }
}

func assertPairs(t *testing.T, r domain.SolveResult, want ...string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	if got := pairs(r); !reflect.DeepEqual(got, want) {
		t.Fatalf("pairs = %v, want %v", got, want)
	}
}

func minPeople(n int) func(*domain.SolveSlot) { return func(s *domain.SolveSlot) { s.MinPeople = n } }
func maxPeople(n int) func(*domain.SolveSlot) { return func(s *domain.SolveSlot) { s.MaxPeople = n } }
func inDept(d, p int) func(*domain.SolveSlot) {
	return func(s *domain.SolveSlot) { s.DepartmentID = d; s.PostID = p }
}
func target(m int) func(*domain.SolveUser) {
	return func(u *domain.SolveUser) { u.TargetMinutes = intp(m) }
}
func maxMin(m int) func(*domain.SolveUser) {
	return func(u *domain.SolveUser) { u.MaxMinutes = intp(m) }
}
func depts(ds ...int) func(*domain.SolveUser) {
	return func(u *domain.SolveUser) { u.DepartmentIDs = ds }
}

func TestSolveHardConstraints(t *testing.T) {
	t.Run("never assigns someone during an ng period", func(t *testing.T) {
		in := base(
			users(user(1), user(2)),
			slots(slot(1, 9, 10, maxPeople(1))),
			avail(domain.SolveAvailability{UserID: 1, Type: "ng", Start: tm(9.5), End: tm(11)}),
		)
		assertPairs(t, solve(t, in, domain.SolveOptions{}), "2:1")
	})

	t.Run("does not double-book overlapping slots, even across departments", func(t *testing.T) {
		in := base(
			users(user(1, depts(1, 2))),
			posts(
				domain.PostScope{ID: 1, DepartmentID: 1},
				domain.PostScope{ID: 2, DepartmentID: 2},
			),
			slots(slot(1, 9, 11), slot(2, 10, 12, inDept(2, 2))),
		)
		r := solve(t, in, domain.SolveOptions{})
		if len(r.Assignments) != 1 {
			t.Fatalf("assignments = %v, want 1", r.Assignments)
		}
		if v := domain.FindViolations(in, r.Assignments); len(v) != 0 {
			t.Fatalf("violations = %v", v)
		}
		if s := domain.FindShortages(in.Slots, r.Assignments); len(s) != 1 {
			t.Fatalf("shortages = %v, want 1", s)
		}
	})

	t.Run("allows back-to-back slots", func(t *testing.T) {
		in := base(users(user(1)), slots(slot(1, 9, 10), slot(2, 10, 11)))
		assertPairs(t, solve(t, in, domain.SolveOptions{}), "1:1", "1:2")
	})

	t.Run("respects max people", func(t *testing.T) {
		in := base(
			users(user(1), user(2), user(3)),
			slots(slot(1, 9, 10, minPeople(3), maxPeople(2))),
		)
		if n := len(solve(t, in, domain.SolveOptions{}).Assignments); n != 2 {
			t.Fatalf("assignments = %d, want 2", n)
		}
	})

	t.Run("only uses people registered in the slot department", func(t *testing.T) {
		in := base(
			users(user(1, depts(2)), user(2)),
			slots(slot(1, 9, 10, minPeople(2))),
		)
		assertPairs(t, solve(t, in, domain.SolveOptions{}), "2:1")
	})

	t.Run("keeps restricted posts to their members", func(t *testing.T) {
		in := base(
			users(user(1), user(2)),
			posts(domain.PostScope{ID: 1, DepartmentID: 1, Restricted: true, MemberIDs: []int{2}}),
			slots(slot(1, 9, 10, minPeople(2))),
		)
		assertPairs(t, solve(t, in, domain.SolveOptions{}), "2:1")
	})
}

func TestSolveShortagesInsteadOfFailing(t *testing.T) {
	t.Run("returns a partial result and reports the missing people", func(t *testing.T) {
		in := base(users(user(1)), slots(slot(1, 9, 10, minPeople(3), maxPeople(3))))
		r := solve(t, in, domain.SolveOptions{})
		assertPairs(t, r, "1:1")
		want := []domain.Shortage{{SlotID: 1, Missing: 2}}
		if got := domain.FindShortages(in.Slots, r.Assignments); !reflect.DeepEqual(got, want) {
			t.Fatalf("shortages = %v, want %v", got, want)
		}
	})

	t.Run("works with no candidates at all", func(t *testing.T) {
		in := base(users(), slots(slot(1, 9, 10)))
		r := solve(t, in, domain.SolveOptions{})
		if len(r.Assignments) != 0 {
			t.Fatalf("assignments = %v", r.Assignments)
		}
		want := []domain.Shortage{{SlotID: 1, Missing: 1}}
		if got := domain.FindShortages(in.Slots, r.Assignments); !reflect.DeepEqual(got, want) {
			t.Fatalf("shortages = %v, want %v", got, want)
		}
	})
}

func TestSolveLockedAssignments(t *testing.T) {
	in := base(
		users(user(1), user(2)),
		slots(slot(1, 9, 11, minPeople(1), maxPeople(1)), slot(2, 10, 12, minPeople(1))),
		locked(domain.Pair{UserID: 1, SlotID: 1}),
	)
	// 枠1は固定で満員。ユーザー1は枠2と重なるので入れない
	assertPairs(t, solve(t, in, domain.SolveOptions{}), "2:2")
}

func TestSolveSoftConstraints(t *testing.T) {
	t.Run("stops at everyone's target hours when nothing else needs filling", func(t *testing.T) {
		var ss []domain.SolveSlot
		for i := 1; i <= 6; i++ {
			ss = append(ss, slot(i, float64(8+i), float64(9+i), minPeople(0), maxPeople(1)))
		}
		in := base(users(user(1, target(120)), user(2, target(120))), slots(ss...))
		r := solve(t, in, domain.SolveOptions{})
		if h1, h2 := hoursOfUser(r, 1), hoursOfUser(r, 2); h1 != 2 || h2 != 2 {
			t.Fatalf("hours = [%d %d], want [2 2]", h1, h2)
		}
	})

	t.Run("prefers even hours within a department over each person's own target", func(t *testing.T) {
		in := base(
			users(user(1, target(120)), user(2, target(60))),
			slots(slot(1, 9, 10, minPeople(0)), slot(2, 10, 11, minPeople(0)), slot(3, 11, 12, minPeople(0))),
		)
		r := solve(t, in, domain.SolveOptions{})
		if hoursOfUser(r, 1) != hoursOfUser(r, 2) {
			t.Fatalf("hours differ: %d vs %d", hoursOfUser(r, 1), hoursOfUser(r, 2))
		}
	})

	t.Run("avoids exceeding a max when others can cover", func(t *testing.T) {
		in := base(
			users(user(1, maxMin(60)), user(2)),
			slots(slot(1, 9, 10, maxPeople(1)), slot(2, 10, 11, maxPeople(1))),
		)
		r := solve(t, in, domain.SolveOptions{})
		if hoursOfUser(r, 1) > 1 {
			t.Fatalf("user 1 has %d hours, want <= 1", hoursOfUser(r, 1))
		}
		if s := domain.FindShortages(in.Slots, r.Assignments); len(s) != 0 {
			t.Fatalf("shortages = %v", s)
		}
	})

	t.Run("prefers people who want the slot", func(t *testing.T) {
		in := base(
			users(user(1), user(2)),
			slots(slot(1, 9, 10, minPeople(1), maxPeople(1))),
			avail(domain.SolveAvailability{UserID: 2, Type: "want", DepartmentID: intp(1), Start: tm(9), End: tm(10)}),
		)
		assertPairs(t, solve(t, in, domain.SolveOptions{}), "2:1")
	})

	t.Run("spreads the load instead of piling it on one person", func(t *testing.T) {
		in := base(
			users(user(1), user(2)),
			slots(slot(1, 9, 10, maxPeople(1)), slot(2, 10, 11, maxPeople(1))),
		)
		r := solve(t, in, domain.SolveOptions{})
		seen := map[int]bool{}
		for _, a := range r.Assignments {
			seen[a.UserID] = true
		}
		if len(seen) != 2 {
			t.Fatalf("distinct users = %d, want 2", len(seen))
		}
	})
}

func TestSolveBalanceWithinEachDepartment(t *testing.T) {
	t.Run("evens out hours per department without evening out a multi-department person across them", func(t *testing.T) {
		// X は 2 部門を掛け持ち。各部門 4 枠（1時間・定員1）を、その部門の 2 人で分ける
		dept := func(departmentID, postID, firstSlot int, startHour float64) []domain.SolveSlot {
			var out []domain.SolveSlot
			for i := 0; i < 4; i++ {
				out = append(out, slot(firstSlot+i, startHour+float64(i), startHour+float64(i)+1,
					inDept(departmentID, postID), minPeople(1), maxPeople(1)))
			}
			return out
		}
		in := base(
			users(user(1, depts(1, 2)), user(2, depts(1)), user(3, depts(2))),
			posts(domain.PostScope{ID: 1, DepartmentID: 1}, domain.PostScope{ID: 2, DepartmentID: 2}),
			slots(append(dept(1, 1, 1, 9), dept(2, 2, 5, 9)...)...),
		)
		r := solve(t, in, domain.SolveOptions{})
		hoursIn := func(userID, departmentID int) int {
			n := 0
			for _, a := range r.Assignments {
				if a.UserID != userID {
					continue
				}
				for _, s := range in.Slots {
					if s.ID == a.SlotID && s.DepartmentID == departmentID {
						n++
					}
				}
			}
			return n
		}
		if a, b := hoursIn(1, 1), hoursIn(2, 1); a != 2 || b != 2 {
			t.Fatalf("dept 1 hours = [%d %d], want [2 2]", a, b)
		}
		if a, b := hoursIn(1, 2), hoursIn(3, 2); a != 2 || b != 2 {
			t.Fatalf("dept 2 hours = [%d %d], want [2 2]", a, b)
		}
	})

	t.Run("keeps each department even on its own", func(t *testing.T) {
		var ss []domain.SolveSlot
		for i := 1; i <= 6; i++ {
			ss = append(ss, slot(i, float64(8+i), float64(9+i), minPeople(1), maxPeople(1)))
		}
		in := base(users(user(1), user(2), user(3)), slots(ss...))
		r := solve(t, in, domain.SolveOptions{})
		for _, u := range []int{1, 2, 3} {
			if n := hoursOfUser(r, u); n != 2 {
				t.Fatalf("user %d has %d hours, want 2", u, n)
			}
		}
	})
}

func TestSolveNobodyLeftOut(t *testing.T) {
	// ユーザー1 は全部「入りたい」、ユーザー2 は特に希望なし。ユーザー3 は大量の固定済みの勤務を持ち、
	// ユーザー4 はほとんど入れない
	t.Run("gives a person with no preference a share even when the wanting person could take it all", func(t *testing.T) {
		var fixedSlots []domain.SolveSlot
		var lockedPairs []domain.Pair
		for i := 0; i < 10; i++ {
			s := slot(100+i, float64(20+i), float64(21+i), maxPeople(1))
			fixedSlots = append(fixedSlots, s)
			lockedPairs = append(lockedPairs, domain.Pair{UserID: 3, SlotID: s.ID})
		}
		var ss []domain.SolveSlot
		for i := 1; i <= 7; i++ {
			ss = append(ss, slot(i, float64(8+i), float64(9+i), maxPeople(1)))
		}
		avs := []domain.SolveAvailability{{UserID: 1, Type: "want", DepartmentID: intp(1), Start: tm(0), End: tm(48)}}
		for _, uid := range []int{3, 4} {
			for i := 2; i <= 7; i++ {
				avs = append(avs, domain.SolveAvailability{UserID: uid, Type: "ng", Start: tm(float64(8 + i)), End: tm(float64(9 + i))})
			}
		}
		in := base(
			users(user(1), user(2), user(3), user(4)),
			slots(ss...),
			fixed(fixedSlots...),
			avail(avs...),
			locked(lockedPairs...),
		)
		r := solve(t, in, domain.SolveOptions{})
		if s := domain.FindShortages(in.Slots, r.Assignments); len(s) != 0 {
			t.Fatalf("shortages = %v", s)
		}
		h1, h2 := hoursOfUser(r, 1), hoursOfUser(r, 2)
		if h2 < 2 {
			t.Fatalf("user 2 has %d hours, want >= 2", h2)
		}
		if d := h1 - h2; d > 1 || d < -1 {
			t.Fatalf("hours differ by %d (%d vs %d), want <= 1", d, h1, h2)
		}
	})

	t.Run("still lets a want break a tie when hours cannot be split evenly", func(t *testing.T) {
		in := base(
			users(user(1), user(2)),
			slots(slot(1, 9, 10, maxPeople(1)), slot(2, 10, 11, maxPeople(1)), slot(3, 11, 12, maxPeople(1))),
			avail(domain.SolveAvailability{UserID: 1, Type: "want", DepartmentID: intp(1), Start: tm(0), End: tm(48)}),
		)
		r := solve(t, in, domain.SolveOptions{})
		if h1, h2 := hoursOfUser(r, 1), hoursOfUser(r, 2); h1 != 2 || h2 != 1 {
			t.Fatalf("hours = [%d %d], want [2 1]", h1, h2)
		}
	})
}

func TestSolveBalanceHours(t *testing.T) {
	hoursOf := func(in domain.SolveInput, r domain.SolveResult) []float64 {
		var out []float64
		for _, u := range in.Users {
			sum := 0.0
			for _, a := range r.Assignments {
				if a.UserID != u.ID {
					continue
				}
				for _, s := range in.Slots {
					if s.ID == a.SlotID {
						sum += float64(s.End-s.Start) / hourMs
					}
				}
			}
			out = append(out, sum)
		}
		return out
	}

	t.Run("evens out hours even against wants and targets", func(t *testing.T) {
		var ss []domain.SolveSlot
		for i := 1; i <= 8; i++ {
			ss = append(ss, slot(i, float64(8+i), float64(9+i), minPeople(1), maxPeople(1)))
		}
		in := base(
			users(user(1, target(240)), user(2, target(60)), user(3, target(60)), user(4, target(60))),
			slots(ss...),
			avail(domain.SolveAvailability{UserID: 1, Type: "want", DepartmentID: intp(1), Start: tm(0), End: tm(48)}),
		)
		strict := solve(t, in, domain.SolveOptions{BalanceHours: true})
		if got, want := hoursOf(in, strict), []float64{2, 2, 2, 2}; !reflect.DeepEqual(got, want) {
			t.Fatalf("hours = %v, want %v", got, want)
		}
		soft := solve(t, in, domain.SolveOptions{})
		if s := domain.FindShortages(in.Slots, soft.Assignments); len(s) != 0 {
			t.Fatalf("shortages = %v", s)
		}
	})

	t.Run("never trades a shortage for evenness", func(t *testing.T) {
		in := base(
			users(user(1), user(2)),
			slots(slot(1, 9, 10, maxPeople(1)), slot(2, 10, 11, maxPeople(1)), slot(3, 11, 12, maxPeople(1))),
			avail(domain.SolveAvailability{UserID: 2, Type: "ng", Start: tm(10), End: tm(12)}),
		)
		r := solve(t, in, domain.SolveOptions{BalanceHours: true})
		if s := domain.FindShortages(in.Slots, r.Assignments); len(s) != 0 {
			t.Fatalf("shortages = %v", s)
		}
	})

	t.Run("counts locked hours of the department toward evenness", func(t *testing.T) {
		fx := []domain.SolveSlot{slot(100, 20, 21, maxPeople(1)), slot(101, 21, 22, maxPeople(1))}
		in := base(
			users(user(1), user(2)),
			slots(slot(1, 9, 10, maxPeople(1)), slot(2, 10, 11, maxPeople(1))),
			fixed(fx...),
			locked(domain.Pair{UserID: 1, SlotID: 100}, domain.Pair{UserID: 1, SlotID: 101}),
		)
		r := solve(t, in, domain.SolveOptions{BalanceHours: true})
		assertPairs(t, r, "2:1", "2:2")
	})
}

func TestFindViolations(t *testing.T) {
	in := base(
		users(user(1), user(2, depts(2))),
		slots(slot(1, 9, 11, maxPeople(1)), slot(2, 10, 12)),
		avail(domain.SolveAvailability{UserID: 1, Type: "ng", Start: tm(8), End: tm(9.5)}),
	)
	v := domain.FindViolations(in, []domain.Pair{{UserID: 1, SlotID: 1}, {UserID: 1, SlotID: 2}, {UserID: 2, SlotID: 1}})
	var got []string
	for _, x := range v {
		got = append(got, fmt.Sprintf("%d:%d:%s", x.UserID, x.SlotID, x.Reason))
	}
	for _, want := range []string{"1:1:unavailable", "1:1:double_booked", "2:1:not_in_department", "1:1:over_capacity"} {
		if !slices.Contains(got, want) {
			t.Errorf("violations %v do not contain %s", got, want)
		}
	}
}

func TestSolveJointPosts(t *testing.T) {
	jointPosts := func() func(*domain.SolveInput) {
		return posts(
			domain.PostScope{ID: 1, DepartmentID: 1, SharedDepartmentIDs: []int{2}},
			domain.PostScope{ID: 2, DepartmentID: 2},
		)
	}

	t.Run("fills a joint slot with people from every joint department", func(t *testing.T) {
		in := base(
			users(user(1), user(2, depts(2)), user(3, depts(3))),
			jointPosts(),
			slots(slot(1, 9, 10, minPeople(3), maxPeople(3))),
		)
		r := solve(t, in, domain.SolveOptions{})
		assertPairs(t, r, "1:1", "2:1")
		if v := domain.FindViolations(in, r.Assignments); len(v) != 0 {
			t.Fatalf("violations = %v", v)
		}
		want := []domain.Violation{{Pair: domain.Pair{UserID: 3, SlotID: 1}, Reason: domain.ReasonNotInDepartment}}
		if got := domain.FindViolations(in, []domain.Pair{{UserID: 3, SlotID: 1}}); !reflect.DeepEqual(got, want) {
			t.Fatalf("violations = %v, want %v", got, want)
		}
	})

	t.Run("rewards wants entered for the person's own joint department", func(t *testing.T) {
		in := base(
			users(user(1), user(2, depts(2))),
			jointPosts(),
			slots(slot(1, 9, 10, maxPeople(1))),
			avail(domain.SolveAvailability{UserID: 2, Type: "want", DepartmentID: intp(2), Start: tm(9), End: tm(10)}),
		)
		assertPairs(t, solve(t, in, domain.SolveOptions{}), "2:1")
	})

	t.Run("counts joint hours toward the person's own department when balancing", func(t *testing.T) {
		// 部門2の 2 は合同の枠（部門1の持ち場）で 2 時間入っている。部門2の枠は 3 が入ると偏りが小さい
		in := base(
			users(user(2, depts(2)), user(3, depts(2))),
			jointPosts(),
			slots(slot(1, 9, 11), slot(2, 13, 15, inDept(2, 2), maxPeople(1))),
			locked(domain.Pair{UserID: 2, SlotID: 1}),
		)
		if r := solve(t, in, domain.SolveOptions{}); !slices.Contains(pairs(r), "3:2") {
			t.Fatalf("pairs = %v, want 3:2", pairs(r))
		}
	})
}

func TestScopeToDepartment(t *testing.T) {
	scopePosts := posts(
		domain.PostScope{ID: 1, DepartmentID: 1},
		domain.PostScope{ID: 2, DepartmentID: 2},
		domain.PostScope{ID: 3, DepartmentID: 3, SharedDepartmentIDs: []int{1}},
	)
	input := base(
		users(user(1, depts(1, 2, 3)), user(2, depts(3))),
		scopePosts,
		slots(
			slot(1, 9, 10),
			slot(2, 9, 10, inDept(2, 2)),
			slot(3, 11, 12, inDept(3, 3)),
		),
	)

	t.Run("only re-solves the department's own and joint slots", func(t *testing.T) {
		scoped := domain.ScopeToDepartment(input, []domain.Pair{{UserID: 1, SlotID: 2}}, 1)
		if got := slotIDs(scoped.Slots); !reflect.DeepEqual(got, []int{1, 3}) {
			t.Fatalf("slots = %v, want [1 3]", got)
		}
		if got := slotIDs(scoped.FixedSlots); !reflect.DeepEqual(got, []int{2}) {
			t.Fatalf("fixed slots = %v, want [2]", got)
		}
		// 対象外の枠の割り当ては、下書きでも固定として扱う
		if want := []domain.Pair{{UserID: 1, SlotID: 2}}; !reflect.DeepEqual(scoped.Locked, want) {
			t.Fatalf("locked = %v, want %v", scoped.Locked, want)
		}
	})

	t.Run("keeps other departments' assignments and avoids clashing with them", func(t *testing.T) {
		r := solve(t, domain.ScopeToDepartment(input, []domain.Pair{{UserID: 1, SlotID: 2}}, 1), domain.SolveOptions{})
		got := pairs(r)
		if slices.Contains(got, "1:1") {
			t.Fatalf("pairs = %v, must not contain 1:1", got)
		}
		if !slices.Contains(got, "1:3") {
			t.Fatalf("pairs = %v, want 1:3", got)
		}
		for _, a := range r.Assignments {
			if a.SlotID == 2 {
				t.Fatalf("assignment to fixed slot 2: %v", a)
			}
		}
	})

	t.Run("counts hours of fixed slots toward the person's target", func(t *testing.T) {
		in := base(
			users(user(1, depts(1, 2), target(60)), user(2)),
			scopePosts,
			slots(slot(1, 13, 14, maxPeople(1)), slot(2, 9, 10, inDept(2, 2))),
		)
		scoped := domain.ScopeToDepartment(in, []domain.Pair{{UserID: 1, SlotID: 2}}, 1)
		// 1 は対象外の枠で目標の 1 時間に達しているので、部門1の枠には 2 が入る
		assertPairs(t, solve(t, scoped, domain.SolveOptions{}), "2:1")
	})
}

func slotIDs(ss []domain.SolveSlot) []int {
	out := []int{}
	for _, s := range ss {
		out = append(out, s.ID)
	}
	return out
}
