package domain

import (
	"strings"
	"testing"
)

// 対象の条件（11-FR-10）: 条件があるときは対象の種類がちょうど1つ。上限は通知と同じ。
func TestCheckTargetConditions(t *testing.T) {
	ok := []TargetCondition{{Key: "食品", Values: []string{"true"}}}
	many := make([]TargetCondition, 11)
	for i := range many {
		many[i] = TargetCondition{Key: "k", Values: []string{"v"}}
	}
	cases := []struct {
		name  string
		conds []TargetCondition
		kinds []string
		bad   bool
	}{
		{"条件なし", nil, nil, false},
		{"種類が1つ", ok, []string{"shop"}, false},
		{"種類が空", ok, nil, true},
		{"種類が2つ", ok, []string{"shop", "exhibit"}, true},
		{"条件は10個まで", many, []string{"shop"}, true},
		{"鍵は100字まで", []TargetCondition{{Key: strings.Repeat("字", 101), Values: []string{"v"}}}, []string{"shop"}, true},
		{"値は50個まで", []TargetCondition{{Key: "k", Values: make([]string, 51)}}, []string{"shop"}, true},
		{"値は空は不可", []TargetCondition{{Key: "k"}}, []string{"shop"}, true},
		{"値は500字まで", []TargetCondition{{Key: "k", Values: []string{strings.Repeat("字", 501)}}}, []string{"shop"}, true},
	}
	for _, c := range cases {
		_, err := CheckTargetConditions(c.conds, c.kinds)
		if (err != nil) != c.bad {
			t.Errorf("%s: err = %v, want bad=%v", c.name, err, c.bad)
		}
	}
}
