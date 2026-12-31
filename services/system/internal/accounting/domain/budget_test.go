package domain

import (
	"errors"
	"testing"
)

const (
	planning = "planning"
	decor    = "decor"
	pr       = "pr"
)

// 2025年の予算案（万円を円に直したもの）。計画書の表と同じ値
func budget2025() Ledger {
	const man = 10000
	l := Ledger{Total: map[Source]int64{
		SourceCommitteeFee: 180 * man,
		SourceSponsorAid:   35 * man,
	}}
	alloc := func(src Source, dept string, amount int64) {
		l.Movements = append(l.Movements, Movement{Source: src, Kind: KindAllocation, From: UnallocatedDept, To: dept, Amount: amount, Reason: "予算案"})
	}
	alloc(SourceCommitteeFee, planning, 55*man)
	alloc(SourceCommitteeFee, decor, 29*man)
	alloc(SourceCommitteeFee, pr, 25*man)
	alloc(SourceCommitteeFee, "management", 7*man)
	alloc(SourceCommitteeFee, "general", 63*man)
	alloc(SourceSponsorAid, planning, 25*man)
	alloc(SourceSponsorAid, decor, 1*man)
	return l
}

func TestBudget2025TotalsMatch(t *testing.T) {
	l := budget2025()
	// 2025年の計画書の合計（学生会 180・後援会 35）と、配当の残りの未配当（学生会 1・後援会 9）が合うこと
	if got := l.Balance(SourceCommitteeFee, UnallocatedDept); got != 1*10000 {
		t.Errorf("student council unallocated = %d, want 10000", got)
	}
	if got := l.Balance(SourceSponsorAid, UnallocatedDept); got != 9*10000 {
		t.Errorf("sponsor unallocated = %d, want 90000", got)
	}
	if got := l.Balance(SourceCommitteeFee, planning); got != 55*10000 {
		t.Errorf("planning = %d", got)
	}
}

func TestTransferWithinSourceOnly(t *testing.T) {
	l := budget2025()
	m := Movement{Source: SourceCommitteeFee, Kind: KindTransfer, From: planning, To: pr, Amount: 10 * 10000}
	if err := l.CheckMovement(m); err != nil {
		t.Fatalf("transfer should be allowed: %v", err)
	}
	l.Movements = append(l.Movements, m)
	if got := l.Balance(SourceCommitteeFee, planning); got != 45*10000 {
		t.Errorf("planning after transfer = %d", got)
	}
	if got := l.Balance(SourceCommitteeFee, pr); got != 35*10000 {
		t.Errorf("pr after transfer = %d", got)
	}
	// 後援会の残りは動かない
	if got := l.Balance(SourceSponsorAid, pr); got != 0 {
		t.Errorf("sponsor pr = %d, want 0", got)
	}
}

func TestTransferCannotExceedGiverRemaining(t *testing.T) {
	l := budget2025()
	m := Movement{Source: SourceSponsorAid, Kind: KindTransfer, From: planning, To: decor, Amount: 26 * 10000}
	if err := l.CheckMovement(m); !errors.Is(err, ErrInsufficient) {
		t.Fatalf("err = %v, want ErrInsufficient", err)
	}
}

func TestTransferRejectsSameDeptAndUnallocated(t *testing.T) {
	l := budget2025()
	same := Movement{Source: SourceCommitteeFee, Kind: KindTransfer, From: pr, To: pr, Amount: 1}
	if err := l.CheckMovement(same); !errors.Is(err, ErrSameDept) {
		t.Errorf("same dept: %v", err)
	}
	toUnalloc := Movement{Source: SourceCommitteeFee, Kind: KindTransfer, From: pr, To: UnallocatedDept, Amount: 1}
	if err := l.CheckMovement(toUnalloc); !errors.Is(err, ErrInvalidMovement) {
		t.Errorf("to unallocated: %v", err)
	}
}

func TestAllocationFromUnallocatedLimit(t *testing.T) {
	l := budget2025()
	ok := Movement{Source: SourceCommitteeFee, Kind: KindAllocation, From: UnallocatedDept, To: "shop", Amount: 1 * 10000}
	if err := l.CheckMovement(ok); err != nil {
		t.Fatalf("allocate 1万 should pass: %v", err)
	}
	over := ok
	over.Amount = 1*10000 + 1
	if err := l.CheckMovement(over); !errors.Is(err, ErrInsufficient) {
		t.Errorf("over allocate: %v", err)
	}
}

func TestSpendNeedsRemainingAndConfirmedOnly(t *testing.T) {
	l := budget2025()
	l.Spends = append(l.Spends, Spend{Source: SourceCommitteeFee, Dept: pr, Amount: 20 * 10000, Confirmed: true})
	// 確定済みの 20万 を引いたあとの残りは 5万
	if got := l.Balance(SourceCommitteeFee, pr); got != 5*10000 {
		t.Fatalf("pr balance = %d, want 50000", got)
	}
	if err := l.CheckSpend(Spend{Source: SourceCommitteeFee, Dept: pr, Amount: 6 * 10000}); !errors.Is(err, ErrInsufficient) {
		t.Errorf("over spend: %v", err)
	}
	// 確定前の支出は残りを減らさず、見込みとして別に数える
	l.Spends = append(l.Spends, Spend{Source: SourceCommitteeFee, Dept: pr, Amount: 4 * 10000})
	if got := l.Balance(SourceCommitteeFee, pr); got != 5*10000 {
		t.Errorf("unconfirmed spend changed balance: %d", got)
	}
	if got := l.Pending(SourceCommitteeFee, pr); got != 4*10000 {
		t.Errorf("pending = %d", got)
	}
}

func TestReversalIsOppositeTransfer(t *testing.T) {
	l := budget2025()
	m := Movement{Source: SourceCommitteeFee, Kind: KindTransfer, From: planning, To: pr, Amount: 10 * 10000, Reason: "展示"}
	l.Movements = append(l.Movements, m)
	before := len(l.Movements)
	r := Reversal(m)
	if err := l.CheckMovement(r); err != nil {
		t.Fatalf("reversal should pass while pr holds the money: %v", err)
	}
	l.Movements = append(l.Movements, r)
	if got := l.Balance(SourceCommitteeFee, planning); got != 55*10000 {
		t.Errorf("planning after reversal = %d, want back to 550000", got)
	}
	if len(l.Movements) != before+1 {
		t.Errorf("history must be kept, got %d movements", len(l.Movements))
	}
}

func TestInvalidAmountAndSource(t *testing.T) {
	l := budget2025()
	if err := l.CheckMovement(Movement{Source: SourceSponsorAid, Kind: KindAllocation, To: planning, Amount: 0}); !errors.Is(err, ErrInvalidAmount) {
		t.Errorf("zero amount: %v", err)
	}
	if err := l.CheckMovement(Movement{Source: "other", Kind: KindAllocation, To: planning, Amount: 1}); !errors.Is(err, ErrInvalidSource) {
		t.Errorf("bad source: %v", err)
	}
}
