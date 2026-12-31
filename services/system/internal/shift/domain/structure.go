package domain

import (
	"errors"
	"sort"
	"strings"
	"time"
	"unicode"
)

// 部門・課・班・持ち場・枠（管理者の設定）の規則。旧 Hono の admin の zod の検査（types.ts）と slots.ts・posts.ts の写し。

// 管理者の設定の失敗。HTTP の出し分けは app 層が行う（旧 Hono の応答の code と同じ）。
var (
	ErrNameTaken             = errors.New("shift: name taken")
	ErrInUse                 = errors.New("shift: in use")
	ErrHasSlots              = errors.New("shift: has slots")
	ErrOverlap               = errors.New("shift: overlap")
	ErrTooManySlots          = errors.New("shift: too many slots")
	ErrUnknownDepartment     = errors.New("shift: unknown department")
	ErrUnknownPost           = errors.New("shift: unknown post")
	ErrMemberNotInDepartment = errors.New("shift: member not in department")
)

const (
	// MaxGeneratedSlots は一度に作る枠の件数の上限（生成しすぎてメモリを使い切るのを防ぐ）
	MaxGeneratedSlots = 10_000
	stepMillis        = 5 * 60_000
)

// Window は時間帯（開始を含み、終了を含まない）。
type Window struct {
	StartsAt time.Time
	EndsAt   time.Time
}

// Interval は重なりを調べる枠（持ち場と時間）。
type Interval struct {
	PostID   int
	StartsAt time.Time
	EndsAt   time.Time
}

// PostInput は持ち場の入力（旧 postBody を検査・整形したもの）。
type PostInput struct {
	Name                string
	Restricted          bool
	MemberIDs           []int
	SharedDepartmentIDs []int
}

// SlotBody は枠の時間と人数（旧 slotBody）。
type SlotBody struct {
	StartsAt  time.Time
	EndsAt    time.Time
	MinPeople int
	MaxPeople int
}

// jsSpace は JavaScript の trim が落とす空白（U+0085 は含まない）。
func jsSpace(r rune) bool {
	return (r != 0x85 && unicode.IsSpace(r)) || r == 0xFEFF
}

// ValidName は名前を前後の空白を除いて、1〜50 文字（JavaScript の文字数 = UTF-16 単位）に収まるか確かめる。
// 整えた名前を返す（旧 zod の trim の後の値）。
func ValidName(s string) (string, bool) {
	t := strings.TrimFunc(s, jsSpace)
	n := 0
	for _, r := range t {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return t, n >= 1 && n <= 50
}

// IsFiveMinute は時刻が 5 分の区切りに乗っているか（旧 isFiveMinute）。
func IsFiveMinute(t time.Time) bool { return t.UnixMilli()%stepMillis == 0 }

// ValidSlotBody は枠の時間と人数の検査（旧 slotBody）。
func ValidSlotBody(b SlotBody) bool {
	return IsFiveMinute(b.StartsAt) && IsFiveMinute(b.EndsAt) && b.EndsAt.After(b.StartsAt) &&
		b.MinPeople >= 0 && b.MaxPeople >= 1 && b.MinPeople <= b.MaxPeople
}

// NormalizePost は持ち場の入力を検査して整える（旧 postBody）。
// 名前は trim して 1〜50 文字、メンバーは 500 件まで、合同の部門は 100 件まで。
// 制限ありの持ち場はメンバーが 1 人以上要る（件数は整える前で数える）。
// メンバーは重複を除き、合同の部門は重複を除いて昇順にする。
func NormalizePost(in PostInput) (PostInput, bool) {
	name, ok := ValidName(in.Name)
	if !ok || len(in.MemberIDs) > 500 || len(in.SharedDepartmentIDs) > 100 {
		return PostInput{}, false
	}
	if in.Restricted && len(in.MemberIDs) == 0 {
		return PostInput{}, false
	}
	out := PostInput{Name: name, Restricted: in.Restricted}
	out.MemberIDs = uniqueInts(in.MemberIDs)
	out.SharedDepartmentIDs = uniqueInts(in.SharedDepartmentIDs)
	sort.Ints(out.SharedDepartmentIDs)
	return out, true
}

// ValidGenerate は枠の自動生成の入力の形（時間帯・枠の長さ・人数）を検査する。
// 持ち場の指定（postId と postIds の件数）は呼び出し側が確かめる。
func ValidGenerate(windows []Window, slotMinutes, minPeople, maxPeople int) bool {
	if len(windows) < 1 || len(windows) > 100 {
		return false
	}
	if slotMinutes < 5 || slotMinutes > 24*60 || slotMinutes%5 != 0 {
		return false
	}
	if minPeople < 0 || maxPeople < 1 || minPeople > maxPeople {
		return false
	}
	for _, w := range windows {
		if !IsFiveMinute(w.StartsAt) || !IsFiveMinute(w.EndsAt) || !w.EndsAt.After(w.StartsAt) {
			return false
		}
	}
	return true
}

// ValidCopy は枠の複製の入力の形（枠の件数 1〜500、日数 1〜30 で各 -60〜60 かつ 0 でない）を検査する。
func ValidCopy(slotIDs, shiftDays []int) bool {
	if len(slotIDs) < 1 || len(slotIDs) > 500 || len(shiftDays) < 1 || len(shiftDays) > 30 {
		return false
	}
	for _, n := range shiftDays {
		if n < -60 || n > 60 || n == 0 {
			return false
		}
	}
	return true
}

// SlotCount は時間帯を枠の長さで区切ったときの件数の見積もり（端数は枠にしない）。
func SlotCount(windows []Window, slotMinutes int) int {
	size := time.Duration(slotMinutes) * time.Minute
	n := 0
	for _, w := range windows {
		n += int(w.EndsAt.Sub(w.StartsAt) / size)
	}
	return n
}

// TileWindows は各時間帯を枠の長さで区切る（端数は捨てる）。
func TileWindows(windows []Window, slotMinutes int) []Window {
	size := time.Duration(slotMinutes) * time.Minute
	var out []Window
	for _, w := range windows {
		for t := w.StartsAt; !t.Add(size).After(w.EndsAt); t = t.Add(size) {
			out = append(out, Window{StartsAt: t, EndsAt: t.Add(size)})
		}
	}
	return out
}

// FindOverlaps は同じ持ち場の中で時間が重なる枠の組を、添字の組で返す（隣り合うだけや別の持ち場は重なりではない）。
// 持ち場の並びは最初に出た順。
func FindOverlaps(items []Interval) [][2]int {
	var order []int
	byPost := map[int][]int{}
	for i, it := range items {
		if _, seen := byPost[it.PostID]; !seen {
			order = append(order, it.PostID)
		}
		byPost[it.PostID] = append(byPost[it.PostID], i)
	}
	var out [][2]int
	for _, post := range order {
		idx := append([]int(nil), byPost[post]...)
		sort.SliceStable(idx, func(a, b int) bool {
			return items[idx[a]].StartsAt.Before(items[idx[b]].StartsAt)
		})
		for a := 0; a < len(idx); a++ {
			for b := a + 1; b < len(idx); b++ {
				if !items[idx[b]].StartsAt.Before(items[idx[a]].EndsAt) {
					break
				}
				out = append(out, [2]int{idx[a], idx[b]})
			}
		}
	}
	return out
}

// PostDepartmentIDs は持ち場に入れる部門。持ち場の部門が先頭で、合同の部門が続く。
func PostDepartmentIDs(p PostScope) []int {
	return append([]int{p.DepartmentID}, p.SharedDepartmentIDs...)
}

// CanWorkPost は人が持ち場に入れるか。持ち場の部門（合同の部門を含む）の所属者であることが前提で、
// restricted な持ち場はさらに登録メンバーに限る。
func CanWorkPost(p PostScope, userID int, userDeptIDs []int) bool {
	inDept := false
	for _, d := range PostDepartmentIDs(p) {
		if contains(userDeptIDs, d) {
			inDept = true
			break
		}
	}
	if !inDept {
		return false
	}
	return !p.Restricted || contains(p.MemberIDs, userID)
}

func uniqueInts(xs []int) []int {
	seen := map[int]bool{}
	out := make([]int, 0, len(xs))
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}
