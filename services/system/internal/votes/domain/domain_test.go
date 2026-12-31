package domain_test

import (
	"strings"
	"testing"

	"github.com/fumikun/hr/services/system/internal/votes/domain"
)

func TestRankRows(t *testing.T) {
	cands := []domain.Candidate{
		{ID: "a", Name: "A", Location: "2F"},
		{ID: "b", Name: "B", Location: "1F"},
		{ID: "c", Name: "C", Location: "3F"},
		{ID: "d", Name: "D", Location: "4F"},
	}
	counts := []domain.Count{{ID: "a", Votes: 5}, {ID: "b", Votes: 5}, {ID: "c", Votes: 2}, {ID: "x", Votes: 3}}
	rows := domain.RankRows(cands, counts, strings.Compare)

	got := ""
	for _, r := range rows {
		rank := "-"
		if r.Rank != nil {
			rank = string(rune('0' + *r.Rank))
		}
		got += r.ID + ":" + rank + " "
	}
	// 同票（a・b）は同順位で、場所の順（1F の b が先）。次の順位は 3 から。票のない d は順位なし
	if want := "b:1 a:1 x:3 c:4 d:- "; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if rows[2].Name != "不明な候補 (x)" {
		t.Errorf("候補一覧にない ID の名前: %q", rows[2].Name)
	}
}
