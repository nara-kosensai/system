package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func renderOrFail(t *testing.T, schema, ui, data string) string {
	t.Helper()
	out, err := RenderSubmissionHTML("販売届", json.RawMessage(schema), json.RawMessage(ui), json.RawMessage(data), PrintMeta{
		FiscalYear: "2026年度", Requirement: "販売届", Organization: "A団体", Participation: "模擬店A", Revision: 3,
		SubmittedAt: time.Date(2027, 1, 2, 6, 4, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestPrintEscapesUserInput(t *testing.T) {
	schema := `{"type":"object","properties":{"memo":{"type":"string","title":"<b>メモ</b>"}}}`
	data := `{"memo":"<script>alert(1)</script>"}`
	out := renderOrFail(t, schema, "{}", data)
	if strings.Contains(out, "<script>alert") {
		t.Fatalf("script tag is not escaped:\n%s", out)
	}
	if !strings.Contains(out, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Errorf("escaped value is missing")
	}
	if strings.Contains(out, "<b>メモ</b>") {
		t.Errorf("title is not escaped")
	}
}

func TestPrintFollowsUIOrder(t *testing.T) {
	schema := `{"type":"object","properties":{
		"a":{"type":"string","title":"項目A"},"b":{"type":"string","title":"項目B"},"c":{"type":"string","title":"項目C"}}}`
	ui := `{"ui:order":["c","a"]}`
	data := `{"a":"1","b":"2","c":"3"}`
	out := renderOrFail(t, schema, ui, data)
	ic, ia, ib := strings.Index(out, "項目C"), strings.Index(out, "項目A"), strings.Index(out, "項目B")
	if !(ic < ia && ia < ib) {
		t.Errorf("order is wrong: C=%d A=%d B=%d", ic, ia, ib)
	}
}

func TestPrintUIOrderWildcard(t *testing.T) {
	schema := `{"type":"object","properties":{"a":{"title":"項目A"},"b":{"title":"項目B"},"c":{"title":"項目C"}}}`
	out := renderOrFail(t, schema, `{"ui:order":["c","*"]}`, `{"a":"1","b":"2","c":"3"}`)
	if !(strings.Index(out, "項目C") < strings.Index(out, "項目A") && strings.Index(out, "項目A") < strings.Index(out, "項目B")) {
		t.Errorf("wildcard order is wrong")
	}
}

func TestPrintTable(t *testing.T) {
	schema := `{"type":"object","properties":{"items":{"title":"販売品","type":"array","items":{"type":"object",
		"properties":{"id":{"type":"string"},"name":{"type":"string","title":"品名"},"price":{"type":"integer","title":"単価"}}}}}}`
	data := `{"items":[{"id":"r1","name":"たこ焼き","price":300},{"id":"r2","name":"焼きそば","price":400}]}`
	out := renderOrFail(t, schema, "{}", data)
	for _, want := range []string{"<table>", "<th>品名</th>", "<th>単価</th>", "<td>たこ焼き</td>", "<td>400</td>"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(out, "<th>id</th>") || strings.Contains(out, "r1</td>") {
		t.Errorf("id column must not be printed")
	}
}

// 様式に残っている x-sensitive は無視し、ふつうの項目として出す（要配慮の仕組みは廃止。11-FR-60）。
func TestPrintIgnoresLegacySensitiveFlag(t *testing.T) {
	schema := `{"type":"object","properties":{
		"name":{"title":"氏名"},
		"health":{"title":"健康","x-sensitive":true}}}`
	data := `{"name":"山田","health":"持病Xの話"}`
	out := renderOrFail(t, schema, "{}", data)
	if !strings.Contains(out, "山田") || !strings.Contains(out, "持病Xの話") || !strings.Contains(out, "健康") {
		t.Errorf("x-sensitive の項目もふつうに出るはず: %s", out)
	}
}

func TestPrintScalarsAndFiles(t *testing.T) {
	schema := `{"type":"object","properties":{
		"ok":{"type":"boolean","title":"同意"},
		"no":{"type":"boolean","title":"辞退"},
		"tags":{"type":"array","title":"分類","items":{"type":"string"}},
		"file":{"type":"string","format":"file-ref","title":"添付"}}}`
	data := `{"ok":true,"no":false,"tags":["飲食","物販"],"file":"0b2f8a4e-7b8e-4c1a-9a57-1f2a3b4c5d6e"}`
	out := renderOrFail(t, schema, "{}", data)
	for _, want := range []string{"はい", "いいえ", "飲食、物販", "（添付ファイル）"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(out, "0b2f8a4e") {
		t.Errorf("file id is printed")
	}
}

func TestPrintMetaAndFooter(t *testing.T) {
	out := renderOrFail(t, `{"type":"object","properties":{}}`, "{}", "{}")
	for _, want := range []string{"2026年度", "A団体", "第3版", "2027年1月2日 15:04", "奈良高専祭 運営システムで出力"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestPrintRejectsNonObjectData(t *testing.T) {
	_, err := RenderSubmissionHTML("x", json.RawMessage(`{}`), nil, json.RawMessage(`[1]`), PrintMeta{})
	if err != ErrDraftInvalid {
		t.Fatalf("err = %v", err)
	}
}
