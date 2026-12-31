// Package highs は割り当ての計算（整数計画）を、HiGHS の実行ファイルを子プロセスとして呼んで行う。
// LP の組み立ては旧 Hono の solver.ts と同じ順・同じ係数・同じ制約にして、文字列まで一致させる。
package highs

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/fumikun/hr/services/system/internal/shift/domain"
)

// 目的関数の重み（旧 solver.ts の WEIGHTS と同じ）
const (
	wShortage    = 50.0
	wMaxExceed   = 40.0
	wTargetDev   = 2.0
	wWant        = 1.5
	wBalance     = 3.0
	wBalanceStr  = 12.0
	balanceCap   = 36.0 // 偏りの1時間あたりの上限
	balanceSegs  = 8    // 偏りの区分線形近似に使う区分の最大数
	hourMillis   = 3_600_000.0
	defaultLimit = 60
)

// Var は LP の変数（人 × 枠）。Hours は枠の時間。
type Var struct {
	Name   string
	UserID int
	SlotID int
	Hours  float64
}

// BuildLP は割り当ての LP（CPLEX LP 形式）と変数を作る。旧 solver.ts の組み立てと同じ。
// 数は JavaScript の String(number) と同じ文字列にする（jsNumber）。計算の順も旧と同じにして値を一致させる。
// 掛け算の直後に足し算をするところは float64(...) で囲み、FMA にならないようにしている。
func BuildLP(in domain.SolveInput, o domain.SolveOptions) (string, []Var) {
	// fixedSlots は時間帯・勤務時間を数えるためだけに使う（変数は作らない）
	allSlots := append(append([]domain.SolveSlot{}, in.Slots...), in.FixedSlots...)
	slotByID := map[int]domain.SolveSlot{}
	for _, s := range allSlots {
		slotByID[s.ID] = s
	}
	userByID := map[int]domain.SolveUser{}
	for _, u := range in.Users {
		userByID[u.ID] = u
	}
	deptsOfSlot := map[int][]int{}
	for _, s := range allSlots {
		deptsOfSlot[s.ID] = domain.SlotDepartmentIDs(in, s)
	}
	// その人がその枠に入るときに勤務時間を数える部門（枠に入れる部門のうち、本人が所属するもの）
	workDepts := func(userID, slotID int) []int {
		var out []int
		for _, d := range deptsOfSlot[slotID] {
			if u, ok := userByID[userID]; ok && contains(u.DepartmentIDs, d) {
				out = append(out, d)
			}
		}
		return out
	}
	lockedBy := map[int][]domain.Pair{}
	for _, l := range in.Locked {
		lockedBy[l.UserID] = append(lockedBy[l.UserID], l)
	}
	lockedCount := map[int]int{}
	for _, l := range in.Locked {
		lockedCount[l.SlotID]++
	}
	lockedHours := func(userID int) float64 {
		n := 0.0
		for _, l := range lockedBy[userID] {
			if s, ok := slotByID[l.SlotID]; ok {
				n = n + float64(s.End-s.Start)/hourMillis
			}
		}
		return n
	}

	// 変数: 入れる人 × 枠
	var vars []Var
	for _, slot := range in.Slots {
		room := slot.MaxPeople - lockedCount[slot.ID]
		if room <= 0 {
			continue
		}
		for _, user := range in.Users {
			if domain.IneligibleReason(in, user, slot) != "" {
				continue
			}
			mine := lockedBy[user.ID]
			if anyPair(mine, func(l domain.Pair) bool { return l.SlotID == slot.ID }) {
				continue
			}
			if anyPair(mine, func(l domain.Pair) bool { return domain.Overlaps(slotByID[l.SlotID], slot) }) {
				continue
			}
			vars = append(vars, Var{
				Name:   fmt.Sprintf("x_%d_%d", user.ID, slot.ID),
				UserID: user.ID,
				SlotID: slot.ID,
				Hours:  float64(slot.End-slot.Start) / hourMillis,
			})
		}
	}

	byUser := map[int][]Var{}
	var userOrder []int
	bySlot := map[int][]Var{}
	for _, v := range vars {
		if _, seen := byUser[v.UserID]; !seen {
			userOrder = append(userOrder, v.UserID)
		}
		byUser[v.UserID] = append(byUser[v.UserID], v)
		bySlot[v.SlotID] = append(bySlot[v.SlotID], v)
	}

	var obj, cons, bounds []string
	n := 0
	sum := func(vs []Var, coef func(Var) float64) string {
		parts := make([]string, len(vs))
		for i, v := range vs {
			parts[i] = term(coef(v), v.Name)
		}
		return strings.Join(parts, " ")
	}
	one := func(Var) float64 { return 1 }

	// 希望: 「入りたい」時間が重なる分だけ報酬
	for _, v := range vars {
		slot := slotByID[v.SlotID]
		w := float64(domain.WantMillis(in.Availabilities, v.UserID, slot, deptsOfSlot[slot.ID])) / hourMillis
		if w > 0 {
			obj = append(obj, term(-wWant*w, v.Name))
		}
	}

	for _, slot := range in.Slots {
		vs := bySlot[slot.ID]
		locked := lockedCount[slot.ID]
		if len(vs) > 0 {
			cons = append(cons, fmt.Sprintf("cap%d: %s <= %s", n, sum(vs, one), jsNumber(float64(slot.MaxPeople-locked))))
			n++
		}
		need := slot.MinPeople - locked
		if need > 0 {
			sh := fmt.Sprintf("sh_%d", slot.ID)
			bounds = append(bounds, fmt.Sprintf("0 <= %s <= %s", sh, jsNumber(float64(need))))
			obj = append(obj, term(wShortage*(float64(slot.End-slot.Start)/hourMillis), sh))
			cons = append(cons, fmt.Sprintf("min%d: %s + 1 %s >= %s", n, sum(vs, one), sh, jsNumber(float64(need))))
			n++
		}
	}

	// 同じ人は同時に2か所に入れない: 各枠の開始時刻に重なる枠は高々1つ
	for _, userID := range userOrder {
		vs := byUser[userID]
		var anchors []int64
		seen := map[int64]bool{}
		for _, v := range vs {
			a := slotByID[v.SlotID].Start
			if !seen[a] {
				seen[a] = true
				anchors = append(anchors, a)
			}
		}
		for _, anchor := range anchors {
			var cover []Var
			for _, v := range vs {
				s := slotByID[v.SlotID]
				if s.Start <= anchor && anchor < s.End {
					cover = append(cover, v)
				}
			}
			if len(cover) > 1 {
				cons = append(cons, fmt.Sprintf("one%d: %s <= 1", n, sum(cover, one)))
				n++
			}
		}
		user := userByID[userID]
		base := lockedHours(userID)
		hoursExpr := sum(vs, func(v Var) float64 { return v.Hours })
		if user.TargetMinutes != nil {
			over := fmt.Sprintf("ov_%d", userID)
			under := fmt.Sprintf("un_%d", userID)
			bounds = append(bounds, fmt.Sprintf("0 <= %s", over), fmt.Sprintf("0 <= %s", under))
			obj = append(obj, term(wTargetDev, over), term(wTargetDev, under))
			cons = append(cons, fmt.Sprintf("tgt%d: %s - 1 %s + 1 %s = %s",
				n, hoursExpr, over, under, jsNumber(float64(*user.TargetMinutes)/60-base)))
			n++
		}
		if user.MaxMinutes != nil {
			ex := fmt.Sprintf("mx_%d", userID)
			bounds = append(bounds, fmt.Sprintf("0 <= %s", ex))
			obj = append(obj, term(wMaxExceed, ex))
			cons = append(cons, fmt.Sprintf("cmax%d: %s - 1 %s <= %s",
				n, hoursExpr, ex, jsNumber(float64(*user.MaxMinutes)/60-base)))
			n++
		}
	}

	// 労働時間の均一化は部門ごとに行う（旧 solver.ts の説明を参照）。
	balanceWeight := wBalance
	if o.BalanceHours {
		balanceWeight = wBalanceStr
	}
	// ずれ d 時間の罰 = 区分線形 Σ slope_k（k 時間目の傾き）。傾きは増えていき、上限で頭打ち
	var slopes []float64
	for k := 1; k <= balanceSegs; k++ {
		slopes = append(slopes, math.Min(balanceWeight*float64(k), balanceCap))
		if balanceWeight*float64(k) >= balanceCap {
			break
		}
	}
	var departmentsInPlay []int
	seenDept := map[int]bool{}
	for _, v := range vars {
		for _, d := range workDepts(v.UserID, v.SlotID) {
			if !seenDept[d] {
				seenDept[d] = true
				departmentsInPlay = append(departmentsInPlay, d)
			}
		}
	}
	for _, deptID := range departmentsInPlay {
		var inDept []Var
		for _, v := range vars {
			if contains(workDepts(v.UserID, v.SlotID), deptID) {
				inDept = append(inDept, v)
			}
		}
		var members []int
		seenMember := map[int]bool{}
		for _, v := range inDept {
			if !seenMember[v.UserID] {
				seenMember[v.UserID] = true
				members = append(members, v.UserID)
			}
		}
		if len(members) < 2 {
			continue
		}
		level := fmt.Sprintf("lv_%d", deptID)
		bounds = append(bounds, level+" free")
		for _, userID := range members {
			var mine []Var
			for _, v := range inDept {
				if v.UserID == userID {
					mine = append(mine, v)
				}
			}
			fixed := 0.0
			for _, l := range lockedBy[userID] {
				s, ok := slotByID[l.SlotID]
				if ok && contains(workDepts(userID, s.ID), deptID) {
					fixed = fixed + float64(s.End-s.Start)/hourMillis
				}
			}
			dev := fmt.Sprintf("bal_%d_%d", deptID, userID)
			bounds = append(bounds, fmt.Sprintf("0 <= %s", dev))
			obj = append(obj, term(1, dev))
			// dev ≧ 各区分の接線（ずれが基準より多い側 / 少ない側のそれぞれ）
			before := 0.0
			for i, slope := range slopes {
				intercept := before - slope*float64(i)
				upRHS := intercept + float64(slope*fixed)
				dnRHS := intercept - float64(slope*fixed)
				cons = append(cons, fmt.Sprintf("bup%d: 1 %s %s %s >= %s",
					n, dev, sum(mine, func(v Var) float64 { return -slope * v.Hours }), term(slope, level), jsNumber(upRHS)))
				n++
				cons = append(cons, fmt.Sprintf("bdn%d: 1 %s %s %s >= %s",
					n, dev, sum(mine, func(v Var) float64 { return slope * v.Hours }), term(-slope, level), jsNumber(dnRHS)))
				n++
				before += slope
			}
		}
	}

	names := make([]string, len(vars))
	for i, v := range vars {
		names[i] = " " + v.Name
	}
	lines := []string{"Minimize", " obj: " + strings.Join(obj, " "), "Subject To"}
	for _, c := range cons {
		lines = append(lines, " "+c)
	}
	lines = append(lines, "Bounds")
	for _, b := range bounds {
		lines = append(lines, " "+b)
	}
	lines = append(lines, "Binary")
	lines = append(lines, names...)
	lines = append(lines, "End")
	return strings.Join(lines, "\n"), vars
}

// term は「+ c x」か「- c x」（旧 solver.ts の term と同じ。c の絶対値を書く）
func term(c float64, v string) string {
	sign := "+"
	if c < 0 {
		sign = "-"
	}
	return sign + " " + jsNumber(math.Abs(c)) + " " + v
}

// jsNumber は JavaScript の String(number) と同じ文字列を返す（整数・小数・指数表記の規則）
func jsNumber(x float64) string {
	if x == 0 {
		return "0" // -0 も 0 と書く
	}
	sign := ""
	if x < 0 {
		sign = "-"
		x = -x
	}
	// 最短で元の値に戻る桁と指数（Go も JavaScript も最短表現。桁の選び方は同じ）
	e := strconv.FormatFloat(x, 'e', -1, 64)
	mant, expStr, _ := strings.Cut(e, "e")
	digits := strings.Replace(mant, ".", "", 1)
	exp, _ := strconv.Atoi(expStr)
	k := len(digits)
	// 小数点の位置（JavaScript の仕様の n）
	nPos := exp + 1
	var s string
	switch {
	case k <= nPos && nPos <= 21:
		s = digits + strings.Repeat("0", nPos-k)
	case 0 < nPos && nPos <= 21:
		s = digits[:nPos] + "." + digits[nPos:]
	case -6 < nPos && nPos <= 0:
		s = "0." + strings.Repeat("0", -nPos) + digits
	default:
		ex := nPos - 1
		es := "+"
		if ex < 0 {
			es = "-"
			ex = -ex
		}
		m := digits[:1]
		if k > 1 {
			m += "." + digits[1:]
		}
		s = m + "e" + es + strconv.Itoa(ex)
	}
	return sign + s
}

func contains(xs []int, x int) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func anyPair(ps []domain.Pair, f func(domain.Pair) bool) bool {
	for _, p := range ps {
		if f(p) {
			return true
		}
	}
	return false
}
