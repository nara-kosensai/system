package app

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

// アンケートの出力（11-FR-76・77）: CSV と XLSX は同じ表。回答者の列は必ず出す。所管部門のスタッフの判定。
func TestSurveyExportsShareOneTable(t *testing.T) {
	ctx := context.Background()
	schema := json.RawMessage(`{"type":"object","properties":{"choice":{"type":"string","title":"選択"},"memo":{"type":"string","title":"メモ"}}}`)
	r := baseRules()
	r.Schema = schema
	f := setup(t, r)
	f.store.answered = []json.RawMessage{json.RawMessage(`{"choice":"=A","memo":"x"}`)}
	req := r.RequirementID

	table, err := f.svc.SurveyTable(ctx, req, ResponseFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(table[0], ","); got != "団体,企画・店名,種類,回答者,状態,回答日時,選択,メモ" {
		t.Fatalf("見出し = %s", got)
	}
	if len(table) != 2 || table[1][6] != "=A" {
		t.Fatalf("行 = %v", table)
	}

	// CSV は BOM つき、数式になる値は ' を付ける（既存の守り）
	csvBody, err := f.svc.SurveyResponsesCSV(ctx, req, ResponseFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(csvBody, []byte("\ufeff")) || !strings.Contains(string(csvBody), "'=A") {
		t.Fatalf("CSV = %q", csvBody)
	}

	// XLSX はシート「回答」に同じ表を入れる。セルは文字列のまま（数式にしない）
	xl, err := f.svc.SurveyResponsesXLSX(ctx, req, ResponseFilter{})
	if err != nil {
		t.Fatal(err)
	}
	book, err := excelize.OpenReader(bytes.NewReader(xl))
	if err != nil {
		t.Fatalf("XLSX が開けない: %v", err)
	}
	defer func() { _ = book.Close() }()
	if v, _ := book.GetCellValue(surveySheet, "G1"); v != "選択" {
		t.Fatalf("G1 = %q", v)
	}
	if v, _ := book.GetCellValue(surveySheet, "G2"); v != "=A" {
		t.Fatalf("G2 = %q（数式ではなく文字列のはず）", v)
	}
}

// 所管部門のスタッフと管理者だけが、要件の回答を集計・出力できる（11-FR-76）。
func TestCanReadResponsesOwnerDept(t *testing.T) {
	ctx := context.Background()
	f := setup(t, baseRules())
	owner, other := uuid.New(), uuid.New()
	f.store.ownerDept = map[uuid.UUID]bool{owner: true}
	req := f.store.rules.RequirementID

	if ok, err := f.svc.CanReadResponses(ctx, Viewer{PersonID: owner}, req); err != nil || !ok {
		t.Fatalf("所管部門のスタッフが読めない: %v %v", ok, err)
	}
	if ok, err := f.svc.CanReadResponses(ctx, Viewer{PersonID: other}, req); err != nil || ok {
		t.Fatalf("所管部門でない人が読めた: %v %v", ok, err)
	}
	if ok, err := f.svc.CanReadResponses(ctx, Viewer{PersonID: other, IsAdmin: true}, req); err != nil || !ok {
		t.Fatalf("管理者が読めない: %v %v", ok, err)
	}
}
