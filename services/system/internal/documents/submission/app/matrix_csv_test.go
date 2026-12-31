package app

import "testing"

func TestCSVSafeEscapesFormulaStart(t *testing.T) {
	cases := map[string]string{
		"=SUM(A1)": "'=SUM(A1)",
		"+1":       "'+1",
		"-x":       "'-x",
		"@cmd":     "'@cmd",
		"\tx":      "'\tx",
		"模擬店":      "模擬店",
		"":         "",
	}
	for in, want := range cases {
		if got := csvSafe(in); got != want {
			t.Errorf("csvSafe(%q) = %q, want %q", in, got, want)
		}
	}
}
