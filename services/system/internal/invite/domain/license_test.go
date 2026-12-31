package domain

import (
	"testing"
	"time"
)

// 組（執行部・放送部）の招待のリンクの属性（2026-12-22 の決定・10-FR-56）。
// 組と役職は二つで一組（年度はない。2026-12-22 の決定）。高実は招待の属性にならず、参加とは両立しない。
func TestNewLinkLicenseAttribute(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	pid := "00000000-0000-4000-8000-000000000001"
	base := func() NewLink {
		return NewLink{Affiliation: "student", ExpiresAt: now.Add(DefaultTTL)}
	}
	cases := []struct {
		name string
		mod  func(*NewLink)
		ok   bool
	}{
		{"執行部の属性（役職つき）", func(n *NewLink) {
			n.LicenseGroup, n.LicenseTitle = "executive", "副会長"
		}, true},
		{"放送部の属性", func(n *NewLink) {
			n.LicenseGroup, n.LicenseTitle = "broadcast", "部長"
		}, true},
		{"高実は招待の属性にならない", func(n *NewLink) {
			n.LicenseGroup, n.LicenseTitle = "committee", "委員"
		}, false},
		{"組の役職がない", func(n *NewLink) { n.LicenseGroup = "executive" }, false},
		{"役職だけ（組がない）", func(n *NewLink) { n.LicenseTitle = "副会長" }, false},
		{"組の属性と参加は両立しない", func(n *NewLink) {
			n.LicenseGroup, n.LicenseTitle = "executive", "副会長"
			n.ParticipationID, n.Role = &pid, "performer"
		}, false},
		{"役職が長すぎる", func(n *NewLink) {
			long := make([]rune, MaxLabel+1)
			for i := range long {
				long[i] = 'あ'
			}
			n.LicenseGroup, n.LicenseTitle = "executive", string(long)
		}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			n := base()
			c.mod(&n)
			err := n.Validate(now)
			if (err == nil) != c.ok {
				t.Fatalf("Validate = %v, want ok=%v", err, c.ok)
			}
		})
	}
}
