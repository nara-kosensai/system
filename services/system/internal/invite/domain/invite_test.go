package domain

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func intp(n int) *int { return &n }

// 作るときの規則（表）: 期限は今から90日以内、参加と役割は両方かなし、上限は1〜10000、名前は100字まで。
func TestNewLinkValidate(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	pidS := uuid.New().String()
	base := func() NewLink {
		return NewLink{Affiliation: "student", ExpiresAt: now.Add(DefaultTTL)}
	}
	cases := []struct {
		name string
		mod  func(*NewLink)
		ok   bool
	}{
		{"既定の期限・所属だけ", func(n *NewLink) {}, true},
		{"参加と役割の両方", func(n *NewLink) { n.ParticipationID, n.Role = &pidS, "performer" }, true},
		{"参加だけ（役割がない）", func(n *NewLink) { n.ParticipationID = &pidS }, false},
		{"役割だけ（参加がない）", func(n *NewLink) { n.Role = "performer" }, false},
		{"役割が不明", func(n *NewLink) { n.ParticipationID, n.Role = &pidS, "owner" }, false},
		{"所属が不明", func(n *NewLink) { n.Affiliation = "alumni" }, false},
		{"期限が過去", func(n *NewLink) { n.ExpiresAt = now.Add(-time.Second) }, false},
		{"期限が今", func(n *NewLink) { n.ExpiresAt = now }, false},
		{"期限が90日ちょうど", func(n *NewLink) { n.ExpiresAt = now.Add(MaxTTL) }, true},
		{"期限が90日を超える", func(n *NewLink) { n.ExpiresAt = now.Add(MaxTTL + time.Minute) }, false},
		{"上限1", func(n *NewLink) { n.MaxUses = intp(1) }, true},
		{"上限0", func(n *NewLink) { n.MaxUses = intp(0) }, false},
		{"上限が最大を超える", func(n *NewLink) { n.MaxUses = intp(MaxUses + 1) }, false},
		{"名前が100字", func(n *NewLink) { n.Label = string(make([]rune, MaxLabel)) }, true},
		{"名前が101字", func(n *NewLink) { n.Label = string(make([]rune, MaxLabel+1)) }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			n := base()
			c.mod(&n)
			err := n.Validate(now)
			if (err == nil) != c.ok {
				t.Fatalf("Validate() = %v, want ok=%v", err, c.ok)
			}
		})
	}
}

// 状態の表: 取り消し・期限切れ・上限まで使い切り・使える。取り消しが最優先。
func TestLinkStatus(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	revoked := now.Add(-time.Hour)
	cases := []struct {
		name string
		l    Life
		want string
	}{
		{"使える", Life{ExpiresAt: now.Add(time.Hour)}, StatusActive},
		{"期限が今（もう使えない）", Life{ExpiresAt: now}, StatusExpired},
		{"期限切れ", Life{ExpiresAt: now.Add(-time.Second)}, StatusExpired},
		{"上限まで使った", Life{ExpiresAt: now.Add(time.Hour), MaxUses: intp(2), Uses: 2}, StatusExhausted},
		{"上限より1少ない", Life{ExpiresAt: now.Add(time.Hour), MaxUses: intp(2), Uses: 1}, StatusActive},
		{"上限なしで何人使っても使える", Life{ExpiresAt: now.Add(time.Hour), Uses: 500}, StatusActive},
		{"取り消し", Life{ExpiresAt: now.Add(time.Hour), RevokedAt: &revoked}, StatusRevoked},
		{"取り消しと期限切れは、取り消しとして見える", Life{ExpiresAt: now.Add(-time.Hour), RevokedAt: &revoked}, StatusRevoked},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.l.Status(now); got != c.want {
				t.Fatalf("Status() = %s, want %s", got, c.want)
			}
			if got := c.l.Usable(now); got != (c.want == StatusActive) {
				t.Fatalf("Usable() = %v", got)
			}
		})
	}
}
