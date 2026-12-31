package app

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
)

// 承認済みの回答だけを集計し、結果に回答者の情報を含めないことを確かめる
func TestAggregateAnswersUsesAnsweredData(t *testing.T) {
	f := setup(t, baseRules())
	f.store.answered = []json.RawMessage{
		json.RawMessage(`{"choice":"A","score":3}`),
		json.RawMessage(`{"choice":"A","score":5}`),
	}
	tallies, err := f.svc.AggregateAnswers(t.Context(), uuid.New(), ResponseFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(tallies) != 2 {
		t.Fatalf("項目数: %d", len(tallies))
	}
	for _, ta := range tallies {
		if ta.Field == "choice" && ta.Counts["A"] != 2 {
			t.Errorf("choice の件数: %+v", ta)
		}
		if ta.Field == "score" && (ta.Sum != 8 || ta.Numbers != 2) {
			t.Errorf("score の集計: %+v", ta)
		}
	}
}
