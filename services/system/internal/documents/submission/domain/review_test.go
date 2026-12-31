package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckDecision(t *testing.T) {
	if err := CheckDecision(DecisionApprove, ""); err != nil {
		t.Fatalf("承認にコメントは不要: %v", err)
	}
	if err := CheckDecision(DecisionReturn, " "); !errors.Is(err, ErrCommentRequired) {
		t.Fatalf("コメントのない差し戻しを通した: %v", err)
	}
	if err := CheckDecision(DecisionReject, ""); !errors.Is(err, ErrCommentRequired) {
		t.Fatalf("理由のない却下を通した: %v", err)
	}
	if err := CheckDecision("revoke", "x"); !errors.Is(err, ErrDecisionInvalid) {
		t.Fatalf("不明な判断を通した: %v", err)
	}
}

func TestStagePassed(t *testing.T) {
	if StagePassed("one", 3, 0) || !StagePassed("one", 3, 1) {
		t.Fatal("通過条件 one の判定が違う")
	}
	if StagePassed("all", 3, 2) || !StagePassed("all", 3, 3) {
		t.Fatal("通過条件 all の判定が違う")
	}
	if StagePassed("all", 0, 0) {
		t.Fatal("担当がいない段を通した")
	}
}

func TestNextStatusAfterApproval(t *testing.T) {
	if st, n := NextStatusAfterApproval(1, 2); st != StatusReviewing || n != 2 {
		t.Fatalf("途中の段: %s %d", st, n)
	}
	if st, _ := NextStatusAfterApproval(2, 2); st != StatusApproved {
		t.Fatalf("最後の段: %s", st)
	}
}

func TestCheckStartReview(t *testing.T) {
	if err := CheckStartReview(StatusSubmitted); err != nil {
		t.Fatal(err)
	}
	if err := CheckStartReview(StatusDraft); !errors.Is(err, ErrStartReviewNotAllowed) {
		t.Fatalf("下書きの審査を始めた: %v", err)
	}
}

func TestCheckReviewerRoleName(t *testing.T) {
	name, err := CheckReviewerRoleName("  模擬店担当者  ")
	if err != nil || name != "模擬店担当者" {
		t.Fatalf("前後の空白を除く: %q %v", name, err)
	}
	if _, err := CheckReviewerRoleName(" \t "); !errors.Is(err, ErrInvalidRoleName) {
		t.Fatalf("空の名前を通した: %v", err)
	}
	if _, err := CheckReviewerRoleName(strings.Repeat("担", MaxReviewerRoleName+1)); !errors.Is(err, ErrInvalidRoleName) {
		t.Fatalf("長すぎる名前を通した: %v", err)
	}
	if _, err := CheckReviewerRoleName(strings.Repeat("担", MaxReviewerRoleName)); err != nil {
		t.Fatalf("50 字の名前を拒んだ: %v", err)
	}
}

func TestIsRoleTableRole(t *testing.T) {
	for _, role := range []string{"officer", "9b1f0c2e-6d3a-4f57-8a1e-2c7d5e8f9a10"} {
		if !IsRoleTableRole(role) {
			t.Fatalf("役割表に載せられる担当を拒んだ: %s", role)
		}
	}
	for _, role := range []string{"", RoleSupervisingTeacher} {
		if IsRoleTableRole(role) {
			t.Fatalf("役割表に載せられないものを通した: %q", role)
		}
	}
}
