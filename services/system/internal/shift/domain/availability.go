// Package domain は希望（シフト）の規則。受付期間・部門ごとの受付・対象日を含む（SPEC-16 16-FR-20）。
// DB と HTTP に依存しない。旧 Hono の server/src/availability と scope の規則を、そのまま写す。
package domain

import (
	"errors"
	"sort"
	"strconv"
	"time"
)

// 5分単位で入力する（旧 Hono と同じ）
const stepMs = 5 * 60_000

// Type は希望の区分。
type Type string

const (
	Want Type = "want" // 入りたい
	OK   Type = "ok"   // 入れる
	NG   Type = "ng"   // 入れない（全部門共通）
)

// Entry は希望の1行。NG は部門を持たない（DepartmentID は nil）。
type Entry struct {
	Type         Type
	DepartmentID *int
	StartsAt     time.Time
	EndsAt       time.Time
}

// Period は受付期間。開始か締切のどちらかが nil なら受付していない扱い。
type Period struct {
	OpensAt  *time.Time
	ClosesAt *time.Time
}

// IsPeriodOpen は受付期間内か。開始を含み、締切を含まない。
func IsPeriodOpen(p Period, now time.Time) bool {
	if p.OpensAt == nil || p.ClosesAt == nil {
		return false
	}
	return !p.OpensAt.After(now) && now.Before(*p.ClosesAt)
}

// EntryError はどの行が、なぜ合わないか。
type EntryError struct {
	Index  int
	Reason string
}

// ValidateEntries は希望の入力を検証する。
//   - 5分単位、終了 > 開始
//   - 「入れない」は全部門共通（部門なし）、「入りたい／入れる」は担当部門のみ
//   - 同じ区分（ng 同士、同じ部門の want/ok 同士）で時間が重ならない
func ValidateEntries(entries []Entry, allowedDepartmentIDs []int) []EntryError {
	var errs []EntryError
	for i, e := range entries {
		bad := func(reason string) { errs = append(errs, EntryError{Index: i, Reason: reason}) }
		if e.StartsAt.UnixMilli()%stepMs != 0 || e.EndsAt.UnixMilli()%stepMs != 0 {
			bad("not_5_minute")
		}
		if !e.EndsAt.After(e.StartsAt) {
			bad("end_before_start")
		}
		switch {
		case e.Type == NG:
			if e.DepartmentID != nil {
				bad("ng_must_be_global")
			}
		case e.DepartmentID == nil:
			bad("department_required")
		case !contains(allowedDepartmentIDs, *e.DepartmentID):
			bad("department_not_assigned")
		}
	}
	// 同じ区分の中で重なり。区分の並びは最初に出た順（旧 Hono の Map の順と同じ）
	var keys []string
	groups := map[string][]int{}
	for i, e := range entries {
		k := RowKey(e)
		if _, seen := groups[k]; !seen {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], i)
	}
	for _, k := range keys {
		idx := append([]int(nil), groups[k]...)
		sort.SliceStable(idx, func(a, b int) bool { return entries[idx[a]].StartsAt.Before(entries[idx[b]].StartsAt) })
		for j := 1; j < len(idx); j++ {
			if entries[idx[j]].StartsAt.Before(entries[idx[j-1]].EndsAt) {
				errs = append(errs, EntryError{Index: idx[j], Reason: "overlap"})
			}
		}
	}
	return errs
}

// RowKey は希望の行の区分（重なりを見る単位・行の比較）。NG は全部門で1つ、ほかは部門ごと。
func RowKey(e Entry) string {
	if e.Type == NG {
		return "ng"
	}
	if e.DepartmentID == nil {
		return "dnull"
	}
	return "d" + strconv.Itoa(*e.DepartmentID)
}

// ErrNotFound は対象の人・持ち場・部門がないこと。
var ErrNotFound = errors.New("shift: not found")

// ErrInvalid は入力の形（期間・日程・設定の組み合わせ）が合わないこと。
var ErrInvalid = errors.New("shift: invalid")

// PeriodClosedError は受付が終わっている（期間外、または受付の終わった部門の行を変えた）。Rows は区分の一覧。
type PeriodClosedError struct{ Rows []string }

func (e *PeriodClosedError) Error() string { return "shift: period closed" }

// EntryErrors は入力の検証に失敗したこと。
type EntryErrors struct{ Errors []EntryError }

func (e *EntryErrors) Error() string { return "shift: invalid entries" }

// ErrDayNotInEvent は、対象日がイベントの日程にないこと。
var ErrDayNotInEvent = errors.New("shift: day not in event")

func contains[T comparable](xs []T, x T) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
