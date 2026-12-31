package domain

import (
	"errors"
	"testing"
	"time"
)

func TestCheckLate(t *testing.T) {
	due := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	before := due.Add(-time.Hour)
	after := due.Add(time.Hour)
	if late, err := CheckLate(&due, before, LatePolicyReject); late || err != nil {
		t.Fatalf("締切の前: late=%v err=%v", late, err)
	}
	if late, err := CheckLate(nil, after, LatePolicyReject); late || err != nil {
		t.Fatalf("締切がないとき: late=%v err=%v", late, err)
	}
	if _, err := CheckLate(&due, after, LatePolicyReject); !errors.Is(err, ErrLate) {
		t.Fatalf("締切後で受け付けない設定を通した: %v", err)
	}
	if late, err := CheckLate(&due, after, LatePolicyAcceptLate); !late || err != nil {
		t.Fatalf("締切後で受け付ける設定: late=%v err=%v", late, err)
	}
}

func TestStartStage(t *testing.T) {
	if got := StartStage(false, 3); got != 1 {
		t.Fatalf("既定は最初の段から: %d", got)
	}
	if got := StartStage(true, 3); got != 3 {
		t.Fatalf("差し戻した段から: %d", got)
	}
	if got := StartStage(true, 0); got != 1 {
		t.Fatalf("段が分からないときは最初から: %d", got)
	}
}

func TestTransitions(t *testing.T) {
	if CanTransit(StatusApproved, StatusSubmitted) {
		t.Fatal("承認済みから提出済みへ直接移れた")
	}
	if err := CheckTransit(StatusReviewing, StatusDraft); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("審査中から下書きへ戻れた: %v", err)
	}
	if !CanTransit(StatusApproved, StatusReturned) {
		t.Fatal("承認の取り消し（承認済み → 差し戻し）が許されていない")
	}
	if CheckEditable(StatusApproved) == nil || CheckEditable(StatusReviewing) == nil {
		t.Fatal("審査中・承認済みの下書きを変えられた")
	}
	if CheckEditable(StatusReturned) != nil {
		t.Fatal("差し戻しの提出を直せない")
	}
	if CheckWithdrawable(StatusReviewing) == nil {
		t.Fatal("審査が始まったあとに取り下げられた")
	}
	if err := CheckWithdrawable(StatusSubmitted); err != nil {
		t.Fatalf("提出済みを取り下げられない: %v", err)
	}
}

func TestCheckRevoke(t *testing.T) {
	if err := CheckRevoke(" ", "a", "b"); !errors.Is(err, ErrRevokeReasonRequired) {
		t.Fatalf("理由なしを通した: %v", err)
	}
	if err := CheckRevoke("誤り", "a", "a"); !errors.Is(err, ErrRevokeApprovers) {
		t.Fatalf("同じ人の二者承認を通した: %v", err)
	}
	if err := CheckRevoke("誤り", "a", ""); !errors.Is(err, ErrRevokeApprovers) {
		t.Fatalf("承認者が一人を通した: %v", err)
	}
	if err := CheckRevoke("誤り", "a", "b"); err != nil {
		t.Fatalf("正しい取り消しを拒んだ: %v", err)
	}
}
