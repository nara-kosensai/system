package domain

import (
	"errors"
	"strings"
	"testing"
)

// 対象の確かめ（12-FR-30・11-FR-10）: 条件は participation_kind だけ・10個まで・字数の上限。
func TestCheckTargetConditions(t *testing.T) {
	ok := []Condition{{Key: "食品", Values: []string{"はい"}}}
	many := make([]Condition, MaxConditions+1)
	for i := range many {
		many[i] = Condition{Key: "k", Values: []string{"v"}}
	}
	cases := []struct {
		name string
		t    Target
		bad  bool
	}{
		{"条件つきの参加の種類", Target{Kind: TargetParticipationKind, ParticipationKind: "shop", Conditions: ok}, false},
		{"条件は参加の種類だけ", Target{Kind: TargetAllStaff, Conditions: ok}, true},
		{"条件は10個まで", Target{Kind: TargetParticipationKind, ParticipationKind: "shop", Conditions: many}, true},
		{"鍵は空不可", Target{Kind: TargetParticipationKind, ParticipationKind: "shop", Conditions: []Condition{{Key: "", Values: []string{"v"}}}}, true},
		{"鍵は100字まで", Target{Kind: TargetParticipationKind, ParticipationKind: "shop", Conditions: []Condition{{Key: strings.Repeat("あ", 101), Values: []string{"v"}}}}, true},
		{"値は0個は不可", Target{Kind: TargetParticipationKind, ParticipationKind: "shop", Conditions: []Condition{{Key: "k"}}}, true},
		{"値は50個まで", Target{Kind: TargetParticipationKind, ParticipationKind: "shop", Conditions: []Condition{{Key: "k", Values: make([]string, 51)}}}, true},
		{"値は500字まで", Target{Kind: TargetParticipationKind, ParticipationKind: "shop", Conditions: []Condition{{Key: "k", Values: []string{strings.Repeat("字", 501)}}}}, true},
		{"選んだ参加の全構成員", Target{Kind: TargetParticipationMembers, ParticipationIDs: []string{"a"}}, false},
		{"選んだ参加は1つ以上", Target{Kind: TargetParticipationMembers}, true},
	}
	for _, c := range cases {
		err := CheckTarget(c.t)
		if (err != nil) != c.bad {
			t.Errorf("%s: err = %v, want bad=%v", c.name, err, c.bad)
		}
	}
}

// お知らせの題名と本文の上限（12-FR-36）: 題名は必須で200字・本文は5000字まで。
func TestCheckAnnouncement(t *testing.T) {
	cases := []struct {
		name, title, body string
		bad               bool
	}{
		{"題名と本文", "説明会", "本文", false},
		{"本文は空でよい", "説明会", "", false},
		{"題名は必須", "", "本文", true},
		{"題名は200字まで", strings.Repeat("題", 200), "", false},
		{"題名は201字は不可", strings.Repeat("題", 201), "", true},
		{"本文は5000字まで", "題", strings.Repeat("字", MaxAnnouncementBody), false},
		{"本文は5001字は不可", "題", strings.Repeat("字", MaxAnnouncementBody+1), true},
	}
	for _, c := range cases {
		err := CheckAnnouncement(c.title, c.body)
		if (err != nil) != c.bad {
			t.Errorf("%s: err = %v, want bad=%v", c.name, err, c.bad)
		}
		if err != nil && !errors.Is(err, ErrInvalidAnnouncement) {
			t.Errorf("%s: err = %v, want ErrInvalidAnnouncement", c.name, err)
		}
	}
}
