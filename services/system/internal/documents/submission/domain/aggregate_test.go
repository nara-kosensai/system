package domain

import (
	"encoding/json"
	"testing"
)

func TestAggregateCountsChoicesAndSumsNumbers(t *testing.T) {
	answers := []json.RawMessage{
		json.RawMessage(`{"rate":"はい","score":4,"tags":["a","b"]}`),
		json.RawMessage(`{"rate":"はい","score":2,"tags":["a"]}`),
		json.RawMessage(`{"rate":"いいえ","score":"","tags":[]}`),
	}
	got, err := Aggregate(answers, FieldKinds{})
	if err != nil {
		t.Fatal(err)
	}
	byField := map[string]Tally{}
	for _, tl := range got {
		byField[tl.Field] = tl
	}
	if c := byField["rate"].Counts; c["はい"] != 2 || c["いいえ"] != 1 || byField["rate"].Answers != 3 {
		t.Fatalf("選択の件数: %+v", byField["rate"])
	}
	if s := byField["score"]; s.Sum != 6 || s.Numbers != 2 {
		t.Fatalf("数値の合計: %+v", s)
	}
	if c := byField["tags"].Counts; c["a"] != 2 || c["b"] != 1 {
		t.Fatalf("複数選択: %+v", byField["tags"])
	}
}

// 自由記述は件数に入らず一覧に入る。選択肢の文字列は件数に入る（11-FR-74・76）
func TestAggregateFreeTextGoesToList(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{
		"comment":{"type":"string","maxLength":500},
		"choice":{"type":"string","enum":["A","B"]},
		"file":{"type":"string","format":"file-ref"}}}`)
	kinds, err := FieldKindsOf(schema, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !kinds.FreeText["comment"] || kinds.FreeText["choice"] || kinds.FreeText["file"] {
		t.Fatalf("自由記述の判定: %v", kinds.FreeText)
	}
	answers := []json.RawMessage{
		json.RawMessage(`{"comment":"おいしい","choice":"A"}`),
		json.RawMessage(`{"comment":"","choice":"A"}`),
		json.RawMessage(`{"comment":"高い"}`),
	}
	got, err := Aggregate(answers, kinds)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range got {
		if tl.Field == "comment" {
			if len(tl.Counts) != 0 || len(tl.Texts) != 2 || tl.Texts[0] != "おいしい" || tl.Answers != 2 {
				t.Fatalf("自由記述: %+v", tl)
			}
		}
		if tl.Field == "choice" && (tl.Counts["A"] != 2 || len(tl.Texts) != 0) {
			t.Fatalf("選択: %+v", tl)
		}
	}
}

// 段階評価（ui:widget = rating）は件数に入り、ほかの数値は合計になる（11-FR-76）
func TestAggregateRatingCountsAndPlainNumbersSum(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{
		"rate":{"type":"integer","minimum":1,"maximum":5},
		"score":{"type":"number"}}}`)
	// ui:order（配列）が入っていても読めること（画面の定義には並びも入る）
	ui := json.RawMessage(`{"ui:order":["rate","score"],"rate":{"ui:widget":"rating"}}`)
	kinds, err := FieldKindsOf(schema, ui)
	if err != nil {
		t.Fatal(err)
	}
	if !kinds.Rating["rate"] || kinds.Rating["score"] {
		t.Fatalf("段階評価の判定: %v", kinds.Rating)
	}
	got, err := Aggregate([]json.RawMessage{
		json.RawMessage(`{"rate":4,"score":2}`),
		json.RawMessage(`{"rate":4,"score":3}`),
	}, kinds)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range got {
		if tl.Field == "rate" && (tl.Counts["4"] != 2 || tl.Numbers != 0) {
			t.Fatalf("段階評価: %+v", tl)
		}
		if tl.Field == "score" && (tl.Sum != 5 || tl.Numbers != 2) {
			t.Fatalf("数値: %+v", tl)
		}
	}
}

func TestFieldKindsEmptySchema(t *testing.T) {
	kinds, err := FieldKindsOf(nil, nil)
	if err != nil || len(kinds.FreeText) != 0 || len(kinds.Rating) != 0 {
		t.Fatalf("空の様式: %+v %v", kinds, err)
	}
}

// 画面の定義に ui:order（配列）があっても、集計の決まりを読める（回帰: 実機の 500）
func TestFieldKindsWithUIOrder(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"a":{"type":"integer"},"b":{"type":"string"}}}`)
	ui := json.RawMessage(`{"ui:order":["a","b"],"a":{"ui:widget":"rating"}}`)
	kinds, err := FieldKindsOf(schema, ui)
	if err != nil {
		t.Fatalf("ui:order で失敗: %v", err)
	}
	if !kinds.Rating["a"] || !kinds.FreeText["b"] {
		t.Fatalf("決まり: %+v", kinds)
	}
}
