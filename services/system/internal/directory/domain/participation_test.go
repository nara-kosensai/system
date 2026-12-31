package domain

import (
	"errors"
	"testing"
)

func TestTransitionHappyPath(t *testing.T) {
	p := &Participation{Status: Applied}
	for _, to := range []Status{Reviewing, Confirmed, Preparing, Ready, Ended, Settled} {
		if err := p.Transition(to, ""); err != nil {
			t.Fatalf("→ %s: %v", to, err)
		}
	}
	if p.Status != Settled {
		t.Fatalf("状態 %s", p.Status)
	}
}

func TestTransitionRejectsIllegalMoves(t *testing.T) {
	cases := []struct {
		from Status
		to   Status
	}{
		{Applied, Confirmed},  // 審査を飛ばせない
		{Confirmed, Ready},    // 準備中を飛ばせない
		{Ready, Settled},      // 終了を飛ばせない
		{Rejected, Reviewing}, // 不採択は戻せない
		{Suspended, Ready},    // 停止は戻せない（再開は別の仕組み）
		{Settled, Applied},
	}
	for _, c := range cases {
		p := &Participation{Status: c.from}
		if err := p.Transition(c.to, "理由"); !errors.Is(err, ErrInvalidTransition) {
			t.Errorf("%s → %s: %v", c.from, c.to, err)
		}
		if p.Status != c.from {
			t.Errorf("失敗した遷移で状態が変わった: %s", p.Status)
		}
	}
}

func TestReasonRequiredForRejectAndStop(t *testing.T) {
	p := &Participation{Status: Reviewing}
	if err := p.Transition(Rejected, ""); !errors.Is(err, ErrReasonRequired) {
		t.Fatalf("理由なしの不採択: %v", err)
	}
	if err := p.Transition(Rejected, "定員超過"); err != nil {
		t.Fatal(err)
	}
	if p.StatusReason != "定員超過" {
		t.Fatalf("理由 %q", p.StatusReason)
	}

	q := &Participation{Status: Ready}
	if err := q.Transition(Suspended, ""); !errors.Is(err, ErrReasonRequired) {
		t.Fatalf("理由なしの停止: %v", err)
	}
	if err := q.Transition(Suspended, "衛生の指摘"); err != nil {
		t.Fatal(err)
	}
}

func TestReadyCanGoBackToPreparing(t *testing.T) {
	p := &Participation{Status: Ready}
	if err := p.Transition(Preparing, ""); err != nil {
		t.Fatalf("差し戻し: %v", err)
	}
	if p.StatusReason != "" {
		t.Fatalf("理由が残った: %q", p.StatusReason)
	}
}

func TestKindAndRoleValues(t *testing.T) {
	for _, k := range []string{"exhibit", "shop", "stage"} {
		if !ValidKind(k) {
			t.Errorf("種類 %s", k)
		}
	}
	if ValidKind("club") || ValidKind("") {
		t.Error("種類の判定が緩い")
	}
	for _, r := range []string{"representative", "cook", "seller", "ingredient_manager", "performer", "member"} {
		if !ValidRole(r) {
			t.Errorf("役割 %s", r)
		}
	}
	if ValidRole("owner") {
		t.Error("役割の判定が緩い")
	}
}
