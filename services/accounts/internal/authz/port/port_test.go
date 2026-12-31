package port

import "testing"

func TestDecide(t *testing.T) {
	admin := &Subject{IsAdmin: true}
	user := &Subject{}
	cases := []struct {
		action string
		s      *Subject
		want   Decision
	}{
		{"me:read", nil, Unauthenticated},
		{"me:read", user, Allow},
		{"me:credentials:write", user, Allow},
		{"accounts:admin", user, Forbidden},
		{"accounts:admin", admin, Allow},
		{"no-such", admin, UnknownAction},
	}
	for _, c := range cases {
		if got := Decide(c.action, c.s); got != c.want {
			t.Errorf("%s %+v = %v, want %v", c.action, c.s, got, c.want)
		}
	}
}
