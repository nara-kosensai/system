package domain

import (
	"errors"
	"testing"
)

// 財源の形: 既定の3つと、other_ と 32 桁の16進数だけを認める
func TestSourceValid(t *testing.T) {
	const hex32 = "0123456789abcdef0123456789abcdef"
	cases := []struct {
		src  Source
		want bool
	}{
		{SourceCommitteeFee, true},
		{SourceReserve, true},
		{SourceSponsorAid, true},
		{Source("other_" + hex32), true},
		{Source("other_" + hex32[1:]), false},                     // 31 桁
		{Source("other_" + hex32 + "0"), false},                   // 33 桁
		{Source("other_0123456789ABCDEF0123456789abcdef"), false}, // 大文字
		{Source("other_"), false},
		{Source("協賛"), false},
		{Source(""), false},
	}
	for _, c := range cases {
		if got := c.src.Valid(); got != c.want {
			t.Errorf("Valid(%q) = %v, want %v", c.src, got, c.want)
		}
	}
	if SourceReserve.Custom() || !Source("other_"+hex32).Custom() {
		t.Errorf("Custom は other_ の財源だけ")
	}
}

// 任意の財源は、年度に作られていなければ使えない。既定の3つは行がなくても使える
func TestCheckSourceNeedsCustomInYear(t *testing.T) {
	custom := Source("other_0123456789abcdef0123456789abcdef")
	l := Ledger{Total: map[Source]int64{custom: 100}}
	if err := l.CheckSource(custom); err != nil {
		t.Fatalf("年度にある任意の財源は使える: %v", err)
	}
	if err := l.CheckSource(SourceReserve); err != nil {
		t.Fatalf("既定の財源は行がなくても使える: %v", err)
	}
	other := Source("other_fedcba9876543210fedcba9876543210")
	if err := l.CheckSource(other); !errors.Is(err, ErrInvalidSource) {
		t.Fatalf("年度にない任意の財源は ErrInvalidSource: %v", err)
	}
	if err := l.CheckMovement(Movement{Source: other, Kind: KindAllocation, To: "d", Amount: 1}); !errors.Is(err, ErrInvalidSource) {
		t.Fatalf("配当でも年度にない財源は ErrInvalidSource: %v", err)
	}
	if err := l.CheckSpend(Spend{Source: other, Dept: "d", Amount: 1, Confirmed: true}); !errors.Is(err, ErrInvalidSource) {
		t.Fatalf("支出でも年度にない財源は ErrInvalidSource: %v", err)
	}
}
