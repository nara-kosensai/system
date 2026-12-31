package domain

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func TestValidConfirmRoles(t *testing.T) {
	cases := []struct {
		name  string
		roles []string
		scope string
		want  error
	}{
		{"空は確認なし", nil, "member", nil},
		{"参加の回答なら役割を指定できる", []string{"representative", "supervising_teacher"}, "participation", nil},
		{"回答者ごとは指定できない", []string{"representative"}, "member", ErrConfirmRolesNotAllowed},
		{"知らない役割", []string{"janitor"}, "participation", ErrConfirmRoleInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := ValidConfirmRoles(c.roles, c.scope); !errors.Is(err, c.want) && err != c.want {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
		})
	}
}

func TestConfirmersDedupesAndKeepsRoleOrder(t *testing.T) {
	rep, cook, teacher := uuid.New(), uuid.New(), uuid.New()
	holders := map[string][]uuid.UUID{
		"representative":      {rep},
		"cook":                {cook, rep}, // 代表は二つの役割を持つが、対象者は一人
		"supervising_teacher": {teacher},
	}
	list, missing := Confirmers([]string{"representative", "cook", "seller", "supervising_teacher"}, holders, nil)
	if len(missing) != 1 || missing[0] != "seller" {
		t.Fatalf("missing = %v", missing)
	}
	if len(list) != 3 {
		t.Fatalf("confirmers = %+v", list)
	}
	if list[0].PersonID != rep || len(list[0].Roles) != 2 || list[0].Roles[0] != "representative" || list[0].Roles[1] != "cook" {
		t.Fatalf("representative entry = %+v", list[0])
	}
	if list[1].PersonID != cook || list[2].PersonID != teacher {
		t.Fatalf("order = %+v", list)
	}
}

func TestAllConfirmedAndRequireConfirmed(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	list := []Confirmer{{PersonID: a}, {PersonID: b}}
	if AllConfirmed(nil, nil) {
		t.Error("no confirmers must not count as confirmed")
	}
	if AllConfirmed(list, map[uuid.UUID]bool{a: true}) {
		t.Error("one of two confirmed must not pass")
	}
	if !AllConfirmed(list, map[uuid.UUID]bool{a: true, b: true}) {
		t.Error("both confirmed must pass")
	}
	if err := RequireConfirmed(nil, false, nil, nil); err != nil {
		t.Errorf("no confirm roles: %v", err)
	}
	if err := RequireConfirmed([]string{"cook"}, false, list, map[uuid.UUID]bool{a: true, b: true}); !errors.Is(err, ErrConfirmationRequired) {
		t.Errorf("not confirming must block: %v", err)
	}
	if err := RequireConfirmed([]string{"cook"}, true, list, map[uuid.UUID]bool{a: true}); !errors.Is(err, ErrConfirmationRequired) {
		t.Errorf("unfinished must block: %v", err)
	}
	if err := RequireConfirmed([]string{"cook"}, true, list, map[uuid.UUID]bool{a: true, b: true}); err != nil {
		t.Errorf("finished must pass: %v", err)
	}
}
