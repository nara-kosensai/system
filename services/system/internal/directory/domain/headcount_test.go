package domain

import "testing"

func TestCheckHeadcount(t *testing.T) {
	rules := DefaultHeadcount(KindShop)
	cases := []struct {
		name   string
		counts map[Role]int
		rule   string
	}{
		{"足りている", map[Role]int{RoleSeller: 3, RoleCook: 4}, ""},
		{"販売が足りない", map[Role]int{RoleSeller: 2, RoleCook: 4}, "headcount-seller-min"},
		{"調理が足りない", map[Role]int{RoleSeller: 3, RoleCook: 3}, "headcount-cook-min"},
		{"空", nil, "headcount-seller-min"},
	}
	for _, c := range cases {
		err := CheckHeadcount(rules, c.counts)
		got := ""
		if rv, ok := err.(*RuleViolation); ok {
			got = rv.Rule
		}
		if got != c.rule {
			t.Errorf("%s: %q want %q", c.name, got, c.rule)
		}
	}
	if err := CheckHeadcount([]HeadcountRule{{Role: RoleSeller, Max: 2}}, map[Role]int{RoleSeller: 3}); err == nil {
		t.Error("上限を超えた")
	}
	if DefaultHeadcount(KindExhibit) != nil {
		t.Error("展示には既定の人数がない")
	}
}
