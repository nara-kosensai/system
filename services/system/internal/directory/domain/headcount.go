package domain

import "errors"

// HeadcountRule は役割ごとの最少・最多の人数（10-FR-42）。Max が 0 なら上限なし。
// 値は年度の設定で持つ（10-FR-47）。ここの既定は、2025 年の要項の例（模擬店）から作った暫定の値。
type HeadcountRule struct {
	Role Role
	Min  int
	Max  int
}

// DefaultHeadcount は種類ごとの暫定の人数の規則。年度の設定ができるまでの既定。
func DefaultHeadcount(kind Kind) []HeadcountRule {
	switch kind {
	case KindShop:
		return []HeadcountRule{
			{Role: RoleSeller, Min: 3},
			{Role: RoleCook, Min: 4},
		}
	}
	return nil
}

// CheckHeadcount は役割ごとの人数を規則と照らす。最初に合わない規則を RuleViolation で返す。
func CheckHeadcount(rules []HeadcountRule, counts map[Role]int) error {
	for _, r := range rules {
		n := counts[r.Role]
		if n < r.Min {
			return &RuleViolation{Rule: "headcount-" + string(r.Role) + "-min"}
		}
		if r.Max > 0 && n > r.Max {
			return &RuleViolation{Rule: "headcount-" + string(r.Role) + "-max"}
		}
	}
	return nil
}

// ErrHeadcountInvalid は人数の規則の値が正しくないとき（役割が重なる、最少が最多より大きい、など）。
var ErrHeadcountInvalid = errors.New("directory: invalid headcount rule")

// ValidateHeadcount は年度の設定として入れる人数の規則を検査する。
func ValidateHeadcount(rules []HeadcountRule) error {
	seen := map[Role]bool{}
	for _, r := range rules {
		if !ValidRole(string(r.Role)) || seen[r.Role] || r.Min < 0 || (r.Max > 0 && r.Max < r.Min) {
			return ErrHeadcountInvalid
		}
		seen[r.Role] = true
	}
	return nil
}
