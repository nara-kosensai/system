package session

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
		{[]Factor{FactorTOTP}, AAL1},
		{[]Factor{FactorPasskey, FactorTOTP}, AAL2},
		{[]Factor{FactorTOTP, FactorTOTP}, AAL1},
		{[]Factor{FactorDev, FactorTOTP}, AAL1},
	}
	for _, c := range cases {
		if got := AALOf(c.f); got != c.want {
			t.Errorf("%v = %s", c.f, got)
		}
	}
}

func TestSessionLifetime(t *testing.T) {
	now := time.Date(2027, 11, 1, 9, 0, 0, 0, time.UTC)
	s := NewSession([16]byte{1}, [16]byte{2}, FactorDev, now, "")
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

func TestStepUpSession(t *testing.T) {
	now := time.Date(2027, 11, 1, 9, 0, 0, 0, time.UTC)
	s := NewSession([16]byte{1}, [16]byte{2}, FactorDev, now.Add(-6*time.Minute), "")
	req := StepUp{MaxAge: 5 * time.Minute, Factors: []Factor{FactorDev}}
	if s.Satisfies(req, now) {
		t.Fatal("6分前の要素で5分のステップアップを満たした")
	}
	s.AddFactor(FactorTOTP, now)
	if s.Satisfies(StepUp{MaxAge: 5 * time.Minute, Factors: []Factor{FactorPasskey}}, now) {
		t.Fatal("要素のないステップアップを満たした")
	}
	if !s.Satisfies(StepUp{MaxAge: 5 * time.Minute, Factors: []Factor{FactorTOTP}}, now) || s.AAL != AAL1 {
		t.Fatal("直近の要素で満たさない")
	}
}

func TestStepUpOIDC(t *testing.T) {
	now := time.Date(2027, 11, 1, 9, 0, 0, 0, time.UTC)
	s := NewSession([16]byte{1}, [16]byte{2}, FactorDev, now, "")
	s.OIDC = &OIDCLogin{SID: "sid", ACR: AAL2, AMR: []string{"hwk", "otp"}}
	s.AuthTime = now.Add(-time.Minute)
	if !s.SatisfiesOIDC(StepUp{MaxAge: 5 * time.Minute, Factors: []Factor{FactorPasskey}}, now) {
		t.Fatal("hwk の再認証を満たさない")
	}
	if s.SatisfiesOIDC(StepUp{MaxAge: 5 * time.Second, Factors: []Factor{FactorPasskey}}, now) {
		t.Fatal("auth_time が古いのに満たした")
	}
	// Microsoft の多要素（mfa）で aal2 のログインは、パスキー・TOTP の再認証として認める
	s.OIDC = &OIDCLogin{SID: "sid", ACR: AAL2, AMR: []string{"pwd", "mfa"}}
	if !s.SatisfiesOIDC(StepUp{MaxAge: 5 * time.Minute, Factors: []Factor{FactorPasskey, FactorTOTP}}, now) {
		t.Fatal("Microsoft の mfa を認めない")
	}
	// mfa でも aal1 なら足りない
	s.OIDC = &OIDCLogin{SID: "sid", ACR: AAL1, AMR: []string{"mfa"}}
	if s.SatisfiesOIDC(StepUp{MaxAge: 5 * time.Minute, Factors: []Factor{FactorPasskey}}, now) {
		t.Fatal("aal1 の mfa を認めた")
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

// Microsoft Entra ID に直接つないだセッション（AMR の先頭が entra）は、期限の内の auth_time だけで再認証を満たす。
func TestSatisfiesOIDCEntraSessionUsesAuthTimeOnly(t *testing.T) {
	now := time.Now()
	entra := &Session{OIDC: &OIDCLogin{AMR: []string{AMREntra, "pwd"}, ACR: AAL1}, AuthTime: now.Add(-time.Minute)}
	req := StepUp{MaxAge: 5 * time.Minute, Factors: []Factor{FactorTOTP}}
	if !entra.SatisfiesOIDC(req, now) {
		t.Fatal("entra のセッションは、期限の内の auth_time で満たす（要素は見ない）")
	}
	old := &Session{OIDC: &OIDCLogin{AMR: []string{AMREntra, "pwd"}, ACR: AAL1}, AuthTime: now.Add(-10 * time.Minute)}
	if old.SatisfiesOIDC(req, now) {
		t.Fatal("期限を過ぎた auth_time は満たさない")
	}
	zero := &Session{OIDC: &OIDCLogin{AMR: []string{AMREntra}, ACR: AAL1}, AuthTime: time.Unix(0, 0)}
	if zero.SatisfiesOIDC(req, now) {
		t.Fatal("auth_time がない（時刻 0）のログインは再認証済みにならない")
	}
	// entra でないセッションの動きは変えない（amr に要素がなければ満たさない）
	other := &Session{OIDC: &OIDCLogin{AMR: []string{"pwd"}, ACR: AAL1}, AuthTime: now.Add(-time.Minute)}
	if other.SatisfiesOIDC(req, now) {
		t.Fatal("entra でなければ、今の要素の規則のまま")
	}
}
