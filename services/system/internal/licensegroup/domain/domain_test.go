package domain

import "testing"

// 名簿を持つ組と、役職の規則。高実は名簿を持たない。
func TestRosterRules(t *testing.T) {
	if ValidRosterCode("committee") || !ValidRosterCode("executive") || !ValidRosterCode("broadcast") {
		t.Fatal("高実は名簿を持たず、執行部・放送部は持つ")
	}
	if _, err := NormalizeTitle("  "); err == nil {
		t.Fatal("空の役職は拒む")
	}
	if got, err := NormalizeTitle(" 会長 "); err != nil || got != "会長" {
		t.Fatalf("NormalizeTitle = %q %v", got, err)
	}
	long := make([]rune, MaxTitle+1)
	for i := range long {
		long[i] = 'a'
	}
	if _, err := NormalizeTitle(string(long)); err == nil {
		t.Fatal("101字の役職は拒む")
	}
}
