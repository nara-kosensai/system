package domain

import "testing"

func TestAggregateCellStatus(t *testing.T) {
	cases := []struct {
		name     string
		statuses []string
		want     string
	}{
		{"行がない", nil, StatusNotStarted},
		{"一つだけ", []string{StatusApproved}, StatusApproved},
		{"最も遅いものを選ぶ", []string{StatusApproved, StatusDraft, StatusSubmitted}, StatusDraft},
		{"差し戻しは提出済より遅い", []string{StatusSubmitted, StatusReturned}, StatusReturned},
		{"却下は他より優先する", []string{StatusApproved, StatusRejected, StatusNotStarted}, StatusRejected},
	}
	for _, c := range cases {
		if got := AggregateCellStatus(c.statuses); got != c.want {
			t.Errorf("%s: got %s want %s", c.name, got, c.want)
		}
	}
}

func TestApplicableTo(t *testing.T) {
	if !ApplicableTo(nil, "shop") || !ApplicableTo([]string{"exhibit", "shop"}, "shop") || ApplicableTo([]string{"exhibit"}, "shop") {
		t.Fatal("対象の種類の当たり判定が違う")
	}
}
