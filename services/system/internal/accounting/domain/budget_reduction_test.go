package domain

import (
	"errors"
	"testing"
)

func TestReductionKeepsFloorAtSpentAndTransfers(t *testing.T) {
	l := Ledger{
		Total: map[Source]int64{SourceCommitteeFee: 1000},
		Movements: []Movement{
			{Source: SourceCommitteeFee, Kind: KindAllocation, From: UnallocatedDept, To: "a", Amount: 600},
			{Source: SourceCommitteeFee, Kind: KindTransfer, From: "a", To: "b", Amount: 100},
		},
		Spends: []Spend{{Source: SourceCommitteeFee, Dept: "a", Amount: 200, Confirmed: true}},
	}
	// 配当 600 − 使った 200 − 融通に出した 100 = 300 まで減らせる
	if err := l.CheckMovement(Movement{Source: SourceCommitteeFee, Kind: KindReduction, From: "a", To: UnallocatedDept, Amount: 300}); err != nil {
		t.Fatalf("300 減らせるはず: %v", err)
	}
	if err := l.CheckMovement(Movement{Source: SourceCommitteeFee, Kind: KindReduction, From: "a", To: UnallocatedDept, Amount: 301}); !errors.Is(err, ErrInsufficient) {
		t.Fatalf("301 は減らせないはず: %v", err)
	}
	// 減らしたあとは、配当の合計と未配当が合う
	l.Movements = append(l.Movements, Movement{Source: SourceCommitteeFee, Kind: KindReduction, From: "a", To: UnallocatedDept, Amount: 300})
	if got := l.Allocated(SourceCommitteeFee, "a"); got != 300 {
		t.Fatalf("配当 = %d, want 300", got)
	}
	if got := l.Balance(SourceCommitteeFee, UnallocatedDept); got != 1000-600+300 {
		t.Fatalf("未配当 = %d", got)
	}
}

func TestReductionMustGoBackToUnallocated(t *testing.T) {
	l := Ledger{Total: map[Source]int64{SourceCommitteeFee: 1000}}
	err := l.CheckMovement(Movement{Source: SourceCommitteeFee, Kind: KindReduction, From: "a", To: "b", Amount: 1})
	if !errors.Is(err, ErrInvalidMovement) {
		t.Fatalf("部署へ移す減らし方は許さない: %v", err)
	}
}
