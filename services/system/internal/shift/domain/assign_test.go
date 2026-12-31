package domain

import "testing"

func TestDepartmentVersionMatchesLegacy(t *testing.T) {
	posts := []PostScope{{ID: 1, DepartmentID: 1, SharedDepartmentIDs: []int{2}}, {ID: 2, DepartmentID: 3}}
	slots := []SolveSlot{
		{ID: 12, DepartmentID: 1, PostID: 1, Start: 1700000100000, End: 1700003700000, MinPeople: 1, MaxPeople: 2},
		{ID: 3, DepartmentID: 1, PostID: 1, Start: 1700000000000, End: 1700003600000, MaxPeople: 4},
		{ID: 4, DepartmentID: 3, PostID: 2, End: 1, MaxPeople: 4},
	}
	pairs := []Pair{{UserID: 10, SlotID: 12}, {UserID: 9, SlotID: 3}, {UserID: 2, SlotID: 12}, {UserID: 1, SlotID: 4}}
	// 期待値は旧 Hono の departmentVersion に同じ入力を入れた結果
	if got := DepartmentVersion(2, posts, slots, pairs); got != "2-7a1e5ee086c3a0e4" {
		t.Errorf("department 2: %s", got)
	}
	if got := DepartmentVersion(9, posts, slots, pairs); got != "9-643d5437104296e2" {
		t.Errorf("empty department: %s", got)
	}
}
