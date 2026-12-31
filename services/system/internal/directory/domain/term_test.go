package domain

import "testing"

func TestCheckGrade(t *testing.T) {
	cases := []struct {
		name  string
		role  Role
		kind  Kind
		grade int
		rule  string
	}{
		{"模擬店の代表者は3年生から", RoleRepresentative, KindShop, 3, ""},
		{"2年生は模擬店の代表者になれない", RoleRepresentative, KindShop, 2, "shop-representative-grade"},
		{"学年が未登録なら模擬店の代表者になれない", RoleRepresentative, KindShop, 0, "grade-required"},
		{"展示の代表者は学年を問わない", RoleRepresentative, KindExhibit, 1, ""},
		{"企画の代表者は学年が未登録でもよい", RoleRepresentative, KindStage, 0, ""},
		{"1年生の模擬店は止めない（登録は運営側で管理）", RoleSeller, KindShop, 1, ""},
		{"2年生は展示なら可", RoleMember, KindExhibit, 2, ""},
		{"学年の未入力は規則の対象外", RoleSeller, KindShop, 0, ""},
		{"4年生は模擬店で販売可", RoleSeller, KindShop, 4, ""},
	}
	for _, c := range cases {
		err := CheckGrade(c.role, c.kind, c.grade)
		got := ""
		if rv, ok := err.(*RuleViolation); ok {
			got = rv.Rule
		} else if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got != c.rule {
			t.Errorf("%s: rule %q, want %q", c.name, got, c.rule)
		}
	}
}
