package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
)

// シフトの割り当ての規則。旧 Hono の assign の types.ts・model.ts・version.ts の写し。時刻はすべてミリ秒（UTC）。

// SolveUser は割り当ての対象の人。
type SolveUser struct {
	ID            int
	TargetMinutes *int
	MaxMinutes    *int
	// DepartmentIDs は所属しているすべての部門
	DepartmentIDs []int
}

// SolveSlot は割り当てる枠。
type SolveSlot struct {
	ID, DepartmentID, PostID int
	Start, End               int64
	MinPeople, MaxPeople     int
}

// SolveAvailability は人の希望（want・ok・ng）。
type SolveAvailability struct {
	UserID       int
	Type         string
	DepartmentID *int
	Start, End   int64
}

// Pair は人と枠の組。JSON は assignment_runs.proposal と API の形（旧 Hono と同じ）。
type Pair struct {
	UserID int `json:"userId"`
	SlotID int `json:"slotId"`
}

// SolveInput は割り当ての入力。
type SolveInput struct {
	Users          []SolveUser
	Posts          []PostScope
	Slots          []SolveSlot
	Availabilities []SolveAvailability
	// Locked は動かさない割り当て（手で固定したもの・公開済み）
	Locked []Pair
	// FixedSlots は対象外の枠。変数は作らず、Locked の時間帯と勤務時間を数えるためだけに使う
	FixedSlots []SolveSlot
}

// SolveOptions は計算の条件。
type SolveOptions struct {
	TimeLimitSeconds int
	// BalanceHours は部門内の勤務時間をそろえることを、希望や目標勤務時間より優先する
	BalanceHours bool
}

// SolveResult は計算の結果。Assignments は新しく割り当てた組（Locked は含まない）。
// Status は "Optimal" か "Time limit reached"。
type SolveResult struct {
	Assignments []Pair
	Status      string
	Objective   float64
}

// Assignment は今の割り当て（旧 assignments の行）。
type Assignment struct {
	UserID, SlotID int
	Source         string // auto・manual
	Locked         bool
	Status         string // draft・confirmed
}

// Pair は人と枠の組だけを取り出す。
func (a Assignment) Pair() Pair { return Pair{UserID: a.UserID, SlotID: a.SlotID} }

// Reason は人が枠に入れない理由（API の値）。
type Reason string

const (
	ReasonNotInDepartment Reason = "not_in_department"
	ReasonPostRestricted  Reason = "post_restricted"
	ReasonUnavailable     Reason = "unavailable"
	ReasonDoubleBooked    Reason = "double_booked"
	ReasonOverCapacity    Reason = "over_capacity"
)

// Violation は割り当ての制約違反（API の形は userId・slotId・reason）。
type Violation struct {
	Pair
	Reason Reason `json:"reason"`
}

// Shortage は最低人数に足りない枠（API の形は slotId・missing）。
type Shortage struct {
	SlotID  int `json:"slotId"`
	Missing int `json:"missing"`
}

// Overlaps は 2 つの枠の時間が重なるか（隣り合うだけは重ならない）。
func Overlaps(a, b SolveSlot) bool { return a.Start < b.End && b.Start < a.End }

func (in SolveInput) post(id int) *PostScope {
	for i := range in.Posts {
		if in.Posts[i].ID == id {
			return &in.Posts[i]
		}
	}
	return nil
}

// SlotDepartmentIDs は枠に入れる部門。持ち場の部門が先頭で、合同の部門が続く。
func SlotDepartmentIDs(in SolveInput, s SolveSlot) []int {
	if p := in.post(s.PostID); p != nil {
		return PostDepartmentIDs(*p)
	}
	return []int{s.DepartmentID}
}

// IneligibleReason は人がこの枠に入れない理由。入れるなら空（時間の重複と定員は見ない）。
func IneligibleReason(in SolveInput, u SolveUser, s SolveSlot) Reason {
	if !slices.ContainsFunc(SlotDepartmentIDs(in, s), func(d int) bool { return slices.Contains(u.DepartmentIDs, d) }) {
		return ReasonNotInDepartment
	}
	if p := in.post(s.PostID); p != nil && !CanWorkPost(*p, u.ID, u.DepartmentIDs) {
		return ReasonPostRestricted
	}
	for _, a := range in.Availabilities {
		if a.UserID == u.ID && a.Type == "ng" && a.Start < s.End && s.Start < a.End {
			return ReasonUnavailable
		}
	}
	return ""
}

// FindViolations は割り当て全体に対する制約違反（pairs の順。1 組に複数あれば並べる）。
func FindViolations(in SolveInput, pairs []Pair) []Violation {
	out := []Violation{}
	slots := make(map[int]SolveSlot, len(in.Slots))
	for _, s := range in.Slots {
		slots[s.ID] = s
	}
	users := make(map[int]SolveUser, len(in.Users))
	for _, u := range in.Users {
		users[u.ID] = u
	}
	count := map[int]int{}
	byUser := map[int][]int{}
	for _, p := range pairs {
		count[p.SlotID]++
		byUser[p.UserID] = append(byUser[p.UserID], p.SlotID)
	}
	for _, p := range pairs {
		s, okS := slots[p.SlotID]
		u, okU := users[p.UserID]
		if !okS || !okU {
			continue
		}
		if r := IneligibleReason(in, u, s); r != "" {
			out = append(out, Violation{p, r})
		}
		if slices.ContainsFunc(byUser[p.UserID], func(id int) bool {
			q, ok := slots[id]
			return ok && id != p.SlotID && Overlaps(q, s)
		}) {
			out = append(out, Violation{p, ReasonDoubleBooked})
		}
		if count[s.ID] > s.MaxPeople {
			out = append(out, Violation{p, ReasonOverCapacity})
		}
	}
	return out
}

// FindShortages は最低人数に足りない枠（枠の順）。
func FindShortages(slots []SolveSlot, pairs []Pair) []Shortage {
	count := map[int]int{}
	for _, p := range pairs {
		count[p.SlotID]++
	}
	out := []Shortage{}
	for _, s := range slots {
		if m := s.MinPeople - count[s.ID]; m > 0 {
			out = append(out, Shortage{s.ID, m})
		}
	}
	return out
}

// WantMillis は枠と重なる「入りたい」の長さ。departmentIDs（枠に入れる部門）のどれかで出した希望を数える。
func WantMillis(avs []SolveAvailability, userID int, s SolveSlot, departmentIDs []int) int64 {
	var n int64
	for _, a := range avs {
		if a.UserID == userID && a.Type == "want" && a.DepartmentID != nil && slices.Contains(departmentIDs, *a.DepartmentID) {
			n += max(0, min(a.End, s.End)-max(a.Start, s.Start))
		}
	}
	return n
}

// ScopeToDepartment は部門ごとの実行用に入力を絞る。その部門の枠（合同の持ち場の枠を含む）だけを割り当て直し、
// ほかの枠の割り当て（下書きを含む）は固定として扱う。
func ScopeToDepartment(in SolveInput, assignments []Pair, departmentID int) SolveInput {
	out := in
	out.Slots, out.Locked = []SolveSlot{}, []Pair{}
	out.FixedSlots = slices.Clone(in.FixedSlots)
	ids := map[int]bool{}
	for _, s := range in.Slots {
		if slices.Contains(SlotDepartmentIDs(in, s), departmentID) {
			out.Slots = append(out.Slots, s)
			ids[s.ID] = true
		} else {
			out.FixedSlots = append(out.FixedSlots, s)
		}
	}
	for _, l := range in.Locked {
		if ids[l.SlotID] {
			out.Locked = append(out.Locked, l)
		}
	}
	for _, a := range assignments {
		if !ids[a.SlotID] {
			out.Locked = append(out.Locked, a)
		}
	}
	return out
}

// DepartmentVersion は部門のシフト表の版（22-FR-75）。枠と割り当てから計算する。
// 移行中は旧 Hono が作った版（画面が持つ If-Match・保存済みの案）とも比べるので、文字列は旧と同じにする。
func DepartmentVersion(departmentID int, posts []PostScope, slots []SolveSlot, pairs []Pair) string {
	postIDs := map[int]bool{}
	for _, p := range posts {
		if slices.Contains(PostDepartmentIDs(p), departmentID) {
			postIDs[p.ID] = true
		}
	}
	mine := [][]int64{}
	ids := map[int]bool{}
	for _, s := range slots {
		if postIDs[s.PostID] {
			mine = append(mine, []int64{int64(s.ID), int64(s.PostID), s.Start, s.End, int64(s.MinPeople), int64(s.MaxPeople)})
			ids[s.ID] = true
		}
	}
	sort.Slice(mine, func(i, j int) bool { return mine[i][0] < mine[j][0] })
	keys := []string{}
	for _, p := range pairs {
		if ids[p.SlotID] {
			keys = append(keys, fmt.Sprintf("%d:%d", p.SlotID, p.UserID))
		}
	}
	sort.Strings(keys)
	body, _ := json.Marshal([]any{mine, keys}) // 数と文字列だけなので失敗しない
	sum := sha256.Sum256(body)
	return strconv.Itoa(departmentID) + "-" + hex.EncodeToString(sum[:])[:16]
}

var versionPattern = regexp.MustCompile(`^([0-9]+)-[0-9a-f]{16}$`)

// VersionDepartment は版に入っている部門の ID。形が違えば ok=false。
func VersionDepartment(version string) (id int, ok bool) {
	m := versionPattern.FindStringSubmatch(version)
	if m == nil {
		return 0, false
	}
	id, err := strconv.Atoi(m[1])
	return id, err == nil
}
