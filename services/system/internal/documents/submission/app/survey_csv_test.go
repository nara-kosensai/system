package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const surveySchema = `{"type":"object","properties":{
	"comment":{"type":"string","title":"感想","maxLength":500},
	"choice":{"type":"string","title":"選択","enum":["A","B"]},
	"photo":{"type":"string","title":"写真","format":"file-ref"},
	"memo":{"type":"string","title":"審査者","x-editableBy":"reviewer"}}}`

// アンケートの CSV は様式の順に列を出し、審査者の欄は出さない。回答者の列は必ず出す（11-FR-76・77）
func TestSurveyCSVColumnsAndRespondent(t *testing.T) {
	ctx := context.Background()
	rules := baseRules()
	rules.Schema = json.RawMessage(surveySchema)
	f := setup(t, rules)
	f.store.answered = []json.RawMessage{
		json.RawMessage(`{"comment":"=cmd","choice":"A","photo":"11111111-1111-1111-1111-111111111111"}`),
	}
	got, err := f.svc.SurveyResponsesCSV(ctx, uuid.New(), ResponseFilter{})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimPrefix(string(got), "\ufeff"), "\n")
	if lines[0] != "団体,企画・店名,種類,回答者,状態,回答日時,感想,選択,写真" {
		t.Fatalf("見出し: %q", lines[0])
	}
	if !strings.Contains(lines[1], "承認済") || !strings.Contains(lines[1], "'=cmd") || !strings.Contains(lines[1], "添付あり") {
		t.Fatalf("行: %q", lines[1])
	}
	if strings.Contains(string(got), "審査者") {
		t.Fatalf("要配慮・審査者の列が出た: %s", got)
	}
}

func TestSurveyValueText(t *testing.T) {
	if s := surveyValueText(true, false); s != "はい" {
		t.Fatalf("真偽: %q", s)
	}
	if s := surveyValueText(2.5, false); s != "2.5" {
		t.Fatalf("数値: %q", s)
	}
	if s := surveyValueText([]any{"a", "b"}, false); s != "a、b" {
		t.Fatalf("複数選択: %q", s)
	}
}
