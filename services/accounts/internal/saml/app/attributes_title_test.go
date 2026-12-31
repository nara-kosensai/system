package app

import (
	"testing"

	"github.com/fumikun/hr/services/accounts/internal/saml/port"
)

// 執行部・放送部の個人の ID は、部門（組の名前か高実の部門）と役職を SAML の属性で渡す（08-FR-27・2026-12-22 の決定）。
// 役職が空なら title は出さない。
func TestAttributesCarryExecutiveDepartmentAndTitle(t *testing.T) {
	id := port.Identity{DisplayName: "山田", Department: "執行部", Title: "副会長"}
	got := map[string]string{}
	for _, a := range attributesOf(id) {
		got[a.Name] = a.Values[0].Value
	}
	if got["department"] != "執行部" || got["title"] != "副会長" || got["displayName"] != "山田" {
		t.Fatalf("attributes = %v", got)
	}

	// 役職がなければ title は出さない
	noTitle := port.Identity{DisplayName: "山田", Department: "放送部"}
	for _, a := range attributesOf(noTitle) {
		if a.Name == "title" {
			t.Fatal("empty title must be omitted")
		}
	}
}
