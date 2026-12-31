package app

import (
	"testing"

	"github.com/fumikun/hr/services/system/internal/documents/domain"
)

// 公開したあとの対象の条件（11-FR-82）: 同じか、外す（空にする）ことだけ。
func TestCheckLockedTargetConditions(t *testing.T) {
	cond := []domain.TargetCondition{{Key: "食品", Values: []string{"true"}}}
	other := []domain.TargetCondition{{Key: "食品", Values: []string{"false"}}}
	base := Requirement{RespondentScope: "participation", TargetKinds: []string{"shop"}, TargetConditions: cond}
	cases := []struct {
		name string
		next []domain.TargetCondition
		bad  bool
	}{
		{"同じ条件", cond, false},
		{"外す", nil, false},
		{"別の条件に変える", other, true},
	}
	for _, c := range cases {
		next := base
		next.TargetConditions = c.next
		if err := checkLocked(base, next); (err != nil) != c.bad {
			t.Errorf("%s: err = %v, want bad=%v", c.name, err, c.bad)
		}
	}
	// 条件のなかったものに、公開のあとで条件を足すのは不可
	none := Requirement{RespondentScope: "participation", TargetKinds: []string{"shop"}}
	next := none
	next.TargetConditions = cond
	if err := checkLocked(none, next); err == nil {
		t.Error("adding a condition after publishing must be refused")
	}
}
