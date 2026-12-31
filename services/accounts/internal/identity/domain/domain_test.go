package domain

import (
	"testing"
	"time"
)

func TestAAL(t *testing.T) {
	cases := []struct {
		f    []Factor
		want AAL
	}{
		{[]Factor{FactorPasskey}, AAL2},
		{[]Factor{FactorMicrosoft}, AAL1},
		{[]Factor{FactorGoogle}, AAL1},
		{[]Factor{FactorGitHub}, AAL1},
		// SSO どうしは2つ目の確認にならない
		{[]Factor{FactorMicrosoft, FactorGoogle}, AAL1},
		{[]Factor{FactorMicrosoft, FactorTOTP}, AAL2},
		{[]Factor{FactorGoogle, FactorRecoveryCode}, AAL2},
		{[]Factor{FactorTOTP}, AAL1},
		{[]Factor{FactorDev, FactorMicrosoft}, AAL1},
		// Entra が多要素（amr に mfa）で確かめた Microsoft のログインは aal2（03-FR-20）
		{[]Factor{FactorMicrosoft, FactorMFA}, AAL2},
		{[]Factor{FactorMicrosoft}, AAL1},
	}
	for _, c := range cases {
		if got := AALOf(c.f); got != c.want {
			t.Errorf("%v = %s", c.f, got)
		}
	}
}

func TestSessionLifetime(t *testing.T) {
	now := time.Date(2027, 11, 1, 9, 0, 0, 0, time.UTC)
	s := NewSession([16]byte{1}, [16]byte{2}, FactorMicrosoft, now, "")
	if !s.Valid(now.Add(11 * time.Hour)) {
		t.Error("11時間の無操作で切れた")
	}
	if s.Valid(now.Add(12 * time.Hour)) {
		t.Error("12時間の無操作で切れない")
	}
	// 使い続けても14日で切れる
	for d := time.Duration(0); d < 14*24*time.Hour; d += 6 * time.Hour {
		s.LastSeenAt = now.Add(d)
	}
	if s.Valid(now.Add(14 * 24 * time.Hour)) {
		t.Error("14日を過ぎても使える")
	}
	if s.NeedsTouch(s.LastSeenAt.Add(4*time.Minute)) || !s.NeedsTouch(s.LastSeenAt.Add(5*time.Minute)) {
		t.Error("最後の利用時刻の更新の間隔が違う")
	}
}

func TestStepUp(t *testing.T) {
	now := time.Date(2027, 11, 1, 9, 0, 0, 0, time.UTC)
	s := NewSession([16]byte{1}, [16]byte{2}, FactorPasskey, now.Add(-6*time.Minute), "")
	req := StepUp{MaxAge: 5 * time.Minute, Factors: []Factor{FactorPasskey, FactorTOTP}, PasskeyAbsentOnly: true}
	if s.Satisfies(req, now, true) {
		t.Fatal("6分前のパスキーで5分のステップアップを満たした")
	}
	s.AddFactor(FactorTOTP, now)
	if s.Satisfies(req, now, true) {
		t.Fatal("パスキーを持つ人が TOTP でステップアップできた")
	}
	if !s.Satisfies(req, now, false) {
		t.Fatal("パスキーを持たない人が TOTP でステップアップできない")
	}
	s.AddFactor(FactorPasskey, now)
	if !s.Satisfies(req, now, true) || s.AAL != AAL2 {
		t.Fatal("再認証の後も満たさない")
	}
}

func TestCanLogin(t *testing.T) {
	p := &Person{Status: StatusActive}
	if p.CanLogin(false) == nil {
		t.Error("有効になっていない人がログインできる")
	}
	if p.CanLogin(true) != nil {
		t.Error("有効な人がログインできない")
	}
	p.IsAdmin = true
	if p.CanLogin(false) != nil {
		t.Error("管理者は常にログインできるはず")
	}
	p.Status = StatusSuspended
	if p.CanLogin(true) == nil {
		t.Error("停止中の人がログインできる")
	}
}
