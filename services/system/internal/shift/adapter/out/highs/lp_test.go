package highs

import (
	"math"
	"testing"

	"github.com/fumikun/hr/services/system/internal/shift/domain"
)

// 数の書き方は JavaScript の String(number) と同じ（旧 solver.ts の LP の文字列と一致させるため）
func TestJsNumber(t *testing.T) {
	// 定数の式は Go が正確に計算してしまうので、変数を通して浮動小数点の加算にする
	a, b := 0.1, 0.2
	cases := map[float64]string{
		0:                      "0",
		math.Copysign(0, -1):   "0",
		1:                      "1",
		-2.5:                   "-2.5",
		0.5:                    "0.5",
		a + b:                  "0.30000000000000004",
		123456789:              "123456789",
		1234.5e10:              "12345000000000",
		1e20:                   "100000000000000000000",
		1e21:                   "1e+21",
		1.2345e25:              "1.2345e+25",
		9007199254740992:       "9007199254740992",
		0.000001:               "0.000001",
		1e-7:                   "1e-7",
		1.5e-7:                 "1.5e-7",
		4.1666666666666667e-7:  "4.1666666666666667e-7",
		-4.1666666666666667e-7: "-4.1666666666666667e-7",
	}
	for x, want := range cases {
		if got := jsNumber(x); got != want {
			t.Errorf("jsNumber(%v) = %q, want %q", x, got, want)
		}
	}
}

// 1 ミリ秒の枠の「入りたい」は係数が指数表記になる（HiGHS がそれを読めることを確かめる）
func TestExponentCoefficientsAreReadByHiGHS(t *testing.T) {
	solver := solverFor(t)
	in := base(
		users(user(1)),
		slots(domain.SolveSlot{ID: 1, DepartmentID: 1, PostID: 1, Start: tm(9), End: tm(9) + 1, MinPeople: 0, MaxPeople: 1}),
		avail(domain.SolveAvailability{UserID: 1, Type: "want", DepartmentID: intp(1), Start: tm(9), End: tm(9) + 1}),
	)
	lp, _ := BuildLP(in, domain.SolveOptions{})
	if !containsExponent(lp) {
		t.Fatalf("LP has no exponent coefficient:\n%s", lp)
	}
	r, err := solver.Solve(t.Context(), in, domain.SolveOptions{})
	if err != nil {
		t.Fatalf("solve: %v", err)
	}
	assertPairs(t, r, "1:1")
}

func containsExponent(lp string) bool {
	for i := 0; i+1 < len(lp); i++ {
		if lp[i] == 'e' && (lp[i+1] == '-' || lp[i+1] == '+') {
			return true
		}
	}
	return false
}
