package app

import (
	"strings"
	"testing"
)

// 学籍番号は出力に出さない（SPEC-19 19-FR-63）。名簿の CSV は学籍番号の列を持たない。
func TestRosterCSVHasNoStudentNumber(t *testing.T) {
	b, err := RosterCSV([]RosterRow{{ParticipationName: "店", DisplayName: "氏名", Email: "a@example.test"}})
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, w := range []string{"学籍", "student"} {
		if strings.Contains(s, w) {
			t.Fatalf("roster CSV must not include %q: %s", w, s)
		}
	}
}
