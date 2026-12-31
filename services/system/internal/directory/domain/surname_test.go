package domain

import "testing"

func TestSurname(t *testing.T) {
	for in, want := range map[string]string{
		"山田 太郎": "山田", "山田　太郎": "山田", " 山田  太郎 ": "山田", "山田太郎": "山…", "": "",
	} {
		if got := Surname(in); got != want {
			t.Errorf("Surname(%q) = %q、want %q", in, got, want)
		}
	}
}

func TestCheckRoleKind(t *testing.T) {
	for _, c := range []struct {
		role Role
		kind Kind
		ok   bool
	}{
		{RoleCook, KindShop, true}, {RoleSeller, KindShop, true}, {RoleIngredientManager, KindShop, true}, {RolePerformer, KindShop, false},
		{RolePerformer, KindStage, true}, {RoleCook, KindStage, false}, {RoleSeller, KindStage, false},
		{RoleMember, KindExhibit, true}, {RoleRepresentative, KindExhibit, true}, {RoleCook, KindExhibit, false}, {RolePerformer, KindExhibit, false},
	} {
		if err := CheckRoleKind(c.role, c.kind); (err == nil) != c.ok {
			t.Errorf("%s / %s: %v", c.role, c.kind, err)
		}
	}
}
