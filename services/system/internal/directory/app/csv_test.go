package app

import (
	"strings"
	"testing"

	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

func TestRosterCSVEscapesFormulas(t *testing.T) {
	out, err := RosterCSV([]RosterRow{{ParticipationName: "=HYPERLINK(\"x\")", Kind: domain.KindShop, DisplayName: "山田 太郎", Email: "@a@example.test", Role: domain.RoleSeller}})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.HasPrefix(s, "\ufeff参加,種類,氏名,メール,役割\n") {
		t.Fatalf("見出し: %q", s)
	}
	if !strings.Contains(s, "'=HYPERLINK") || !strings.Contains(s, "'@a@example.test") {
		t.Fatalf("式の先頭が守られていない: %q", s)
	}
}
