package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/printlayout"
)

func testdata(t *testing.T, name string) json.RawMessage {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		img.Set(x, h/2, color.Black)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

var jan2 = time.Date(2027, 1, 2, 6, 4, 0, 0, time.UTC)

// 販売届の版面: 見本の PDF と同じ部品が出て、回答が一つも落ちない。
// PRINT_HTML_OUT を付けると、見た目を確かめるための HTML を書き出す。
func TestRenderLayoutSalesForm(t *testing.T) {
	ui := testdata(t, "sales_ui.json")
	l, err := printlayout.FromUISchema(ui)
	if err != nil || l == nil {
		t.Fatalf("layout = %v, err = %v", l, err)
	}
	approved := jan2.Add(48 * time.Hour)
	hist := PrintHistory{
		Revisions: []PrintRevision{{Number: 2, SubmittedAt: jan2}, {Number: 1, SubmittedAt: jan2.Add(-24 * time.Hour)}},
		Reviews: []PrintReview{
			{RevisionNumber: 1, Role: "officer", Decision: "return", Reason: "加熱時間を明記してください"},
			{RevisionNumber: 2, Role: "section", Decision: "approve"},
			{RevisionNumber: 2, Role: "section", Decision: "revoke", Reason: "内部の理由"},
		},
		ApprovedAt: &approved,
	}
	load := func(_ context.Context, id uuid.UUID) (FileContent, bool) {
		if id[15] == 2 {
			return FileContent{Name: "ソース.pdf", Data: []byte("%PDF-1.7")}, true
		}
		return FileContent{Name: "表示.png", Data: pngOf(t, 600, 400)}, true
	}
	html, err := RenderLayoutHTML(context.Background(), l, testdata(t, "sales_schema.json"), ui, testdata(t, "sales_data.json"),
		PrintMeta{FiscalYear: "2026年度", Requirement: "販売届", Revision: 2, SubmittedAt: jan2}, hist, load)
	if err != nil {
		t.Fatal(err)
	}
	if out := os.Getenv("PRINT_HTML_OUT"); out != "" {
		if err := os.WriteFile(out, html, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := string(html)
	for _, want := range []string{
		"高専祭模擬店販売願（食品・物品）", "■団体名", "たこやき60", "480 食", "お好みソース30g×50",
		"教員氏名：教員 太郎", "食材管理者氏名：食材 一", "差し戻し：加熱時間を明記してください",
		`src="data:image/png;base64,`, "ソース.pdf", "2027年1月4日", "2026年度　第2版　2027年1月2日 15:04 提出",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("%q がない", want)
		}
	}
	for _, bad := range []string{"その他の項目", "内部の理由", "ZgotmplZ"} {
		if strings.Contains(s, bad) {
			t.Errorf("%q が出ている", bad)
		}
	}
	// 選んだもの（販売形態1・アレルゲン6・宣誓3）だけに印が付く
	if n := strings.Count(s, `aria-label="選択"`); n != 10 {
		t.Errorf("印の数 = %d, want 10", n)
	}
}

func render(t *testing.T, schema, ui, data string) string {
	t.Helper()
	l, err := printlayout.FromUISchema(json.RawMessage(ui))
	if err != nil {
		t.Fatal(err)
	}
	html, err := RenderLayoutHTML(context.Background(), l, json.RawMessage(schema), json.RawMessage(ui), json.RawMessage(data), PrintMeta{Requirement: "届"}, PrintHistory{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return string(html)
}

// 版面にない項目と、版面にない列を持つ表は「その他の項目」に出る。廃止した x-sensitive の印は無視する。
func TestRenderLayoutKeepsUnplacedAnswers(t *testing.T) {
	schema := `{"properties":{
"a":{"type":"string","title":"甲"},"b":{"type":"string","title":"乙"},"empty":{"type":"string","title":"空欄"},
"secret":{"type":"string","title":"持病","x-sensitive":true},
"t":{"type":"array","title":"表","items":{"type":"object","properties":{"id":{"type":"string"},"n":{"type":"string","title":"名"},"m":{"type":"string","title":"備考"}}}}}}`
	ui := `{"ui:print":{"blocks":[
{"type":"table","rows":[[{"text":"{a} {secret}"}]]},
{"type":"grid","columns":[{"key":"n","label":"名"}],"groups":[{"field":"t","slots":3}]}]}}`
	s := render(t, schema, ui, `{"a":"<b>い</b>","b":"ろ","secret":"ひみつ","t":[{"id":"x","n":"は","m":"に"}]}`)
	rest := s[strings.Index(s, "その他の項目"):]
	for _, want := range []string{"乙", "ろ", "備考", "に"} {
		if !strings.Contains(rest, want) {
			t.Errorf("その他に %q がない", want)
		}
	}
	for _, bad := range []string{"甲", "空欄"} {
		if strings.Contains(rest, bad) {
			t.Errorf("その他に %q が出ている", bad)
		}
	}
	if !strings.Contains(s, "ひみつ") || strings.Contains(s, "<b>い") {
		t.Error("x-sensitive の印の付いた値が出ていないか、エスケープしていない値が出ている")
	}
}

// 用意したマスより多い回答も、すべて出る。
func TestRenderLayoutGrowsPastSlots(t *testing.T) {
	schema := `{"properties":{"t":{"type":"array","items":{"type":"object","properties":{"n":{"type":"string"}}}}}}`
	ui := `{"ui:print":{"blocks":[{"type":"grid","perRow":3,"columns":[{"key":"n"}],"groups":[{"field":"t","slots":3}]}]}}`
	s := render(t, schema, ui, `{"t":[{"n":"v1"},{"n":"v2"},{"n":"v3"},{"n":"v4"}]}`)
	if !strings.Contains(s, "v4") || strings.Count(s, `class="slot"`) != 6 {
		t.Errorf("マスが足りない: %d", strings.Count(s, `class="slot"`))
	}
}

func TestLayoutRejectsMistakes(t *testing.T) {
	for name, ui := range map[string]string{
		"知らない部品":  `{"ui:print":{"blocks":[{"type":"tabel","rows":[[{"text":"a"}]]}]}}`,
		"知らない鍵":   `{"ui:print":{"blocks":[{"type":"heading","txt":"a"}]}}`,
		"部品なし":    `{"ui:print":{"blocks":[]}}`,
		"大きすぎる行数": `{"ui:print":{"blocks":[{"type":"table","each":"a","min":100000,"rows":[[{"text":"a"}]]}]}}`,
	} {
		if _, err := printlayout.FromUISchema(json.RawMessage(ui)); !errors.Is(err, printlayout.ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if l, err := printlayout.FromUISchema(json.RawMessage(`{"ui:order":["a"]}`)); l != nil || err != nil {
		t.Errorf("版面なし: %v %v", l, err)
	}
}

func TestPrintImage(t *testing.T) {
	big, mime := printImage(pngOf(t, 3200, 1000))
	cfg, _, err := image.DecodeConfig(bytes.NewReader(big))
	if err != nil || mime != "image/jpeg" || cfg.Width != printImageEdge || cfg.Height != 500 {
		t.Errorf("mime=%s size=%dx%d err=%v", mime, cfg.Width, cfg.Height, err)
	}
	if _, mime := printImage([]byte("%PDF-1.7")); mime != "" {
		t.Errorf("PDF を画像として扱った: %s", mime)
	}
}
