package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"sort"
	"strings"
	"time"
)

// 入力フォーム型の提出を PDF にするための HTML（SPEC-13 13-FR-25）。
// 様式の UI Schema（ui:order）と JSON Schema（title・format）から、項目の並びと見出しを決める。
// 値は html/template で組むので、利用者の入力は自動で エスケープされる（文字列の連結で HTML を作らない）。

// PrintMeta は書類の見出しに出す、提出の情報。
type PrintMeta struct {
	FiscalYear    string    // 2026年度 など
	Requirement   string    // 要件の名前
	Organization  string    // 団体の名前
	Participation string    // 参加の名前
	Revision      int       // 版（第N版）
	SubmittedAt   time.Time // 提出した時刻（JST で出す）
}

// jst は表示の時刻の場所（tzdata に頼らない固定の +9 時）
var jst = time.FixedZone("JST", 9*60*60)

// fileRefText は添付ファイルの項目の表示（中身は PDF に入れない。添付は ZIP の中の別のファイル）
const fileRefText = "（添付ファイル）"

// printNode は JSON Schema の項目のうち、印刷に使う部分。
// JSON Schema には true や false の項目もあるので、読めない項目は空として扱う。
type printNode struct {
	Title      string          `json:"title"`
	Format     string          `json:"format"`
	Properties json.RawMessage `json:"properties"`
	Items      json.RawMessage `json:"items"`
}

func nodeOf(raw json.RawMessage) printNode {
	var n printNode
	_ = json.Unmarshal(raw, &n) // 型が違う項目は、その項目だけ空になる
	return n
}

// printField は画面に出す一つの項目。Text・Children・Table のどれか一つを使う。
type printField struct {
	Label    string
	Text     string
	Children []printField
	Table    *printTable
}

type printTable struct {
	Headers []string
	Rows    [][]string
}

type printMetaRow struct{ Key, Value string }

type printPage struct {
	Title  string
	Meta   []printMetaRow
	Fields []printField
}

// members はオブジェクトの値と、鍵の順を返す。
// 鍵の順は JSON の書いてある順。ただし jsonb に保存された様式は作った人の順ではなく jsonb の並びになる
// （短い鍵から）。だから並びは ui:order で決めるのが確かな方法で、ui:order がなければこの順になる。
func members(raw json.RawMessage) (map[string]json.RawMessage, []string) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, nil
	}
	keys, err := keysInOrder(raw)
	if err != nil {
		keys = make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys) // 書いてある順が読めないときは鍵の名前の順
	}
	return m, keys
}

// keysInOrder は JSON のオブジェクトの鍵を、書いてある順に返す。
func keysInOrder(raw json.RawMessage) ([]string, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, fmt.Errorf("submission: not a JSON object")
	}
	var keys []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := tok.(string)
		if !ok {
			return nil, fmt.Errorf("submission: object key is not a string")
		}
		keys = append(keys, key)
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return nil, err
		}
	}
	return keys, nil
}

// orderKeys は UI の ui:order の順に鍵を並べ直す。ui:order にない鍵は、後ろに元の順で付く。
// ui:order の "*" は、そこに残りの鍵をすべて置く位置。ui:order がなければ元の順のまま。
func orderKeys(ui map[string]json.RawMessage, keys []string) []string {
	var listed []string
	if raw, ok := ui["ui:order"]; ok {
		_ = json.Unmarshal(raw, &listed)
	}
	if len(listed) == 0 {
		return keys
	}
	have := map[string]bool{}
	for _, k := range keys {
		have[k] = true
	}
	seen := map[string]bool{}
	var out []string
	add := func(k string) {
		if have[k] && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for _, k := range listed {
		if k == "*" {
			for _, r := range keys {
				add(r)
			}
			continue
		}
		add(k)
	}
	for _, k := range keys {
		add(k)
	}
	return out
}

// renderFields は、オブジェクトの様式と UI の定義と値から、項目を並び順に作る。
func renderFields(schema, ui json.RawMessage, data map[string]json.RawMessage) []printField {
	props, propKeys := members(nodeOf(schema).Properties)
	uiMap, _ := members(ui)
	var out []printField
	for _, key := range orderKeys(uiMap, propKeys) {
		ps := props[key]
		pn := nodeOf(ps)
		label := pn.Title
		if label == "" {
			label = key
		}
		out = append(out, fieldOf(label, ps, uiMap[key], data[key]))
	}
	return out
}

// fieldOf は一つの項目を画面の形にする。オブジェクトは入れ子の定義に、表（配列のオブジェクト）は表にする。
func fieldOf(label string, schema, ui, val json.RawMessage) printField {
	if len(val) == 0 {
		return printField{Label: label}
	}
	n := nodeOf(schema)
	switch firstByte(val) {
	case '{':
		if props, _ := members(n.Properties); len(props) > 0 {
			m, _ := members(val)
			return printField{Label: label, Children: renderFields(schema, ui, m)}
		}
	case '[':
		if props, _ := members(nodeOf(n.Items).Properties); len(props) > 0 {
			uiMap, _ := members(ui)
			return printField{Label: label, Table: tableOf(n.Items, uiMap["items"], val)}
		}
	}
	return printField{Label: label, Text: scalarText(schema, ui, val)}
}

// tableOf は表（配列のオブジェクト）の列と行を作る。id の列は行の番号に使うので出さない。
func tableOf(items, ui, val json.RawMessage) *printTable {
	pm, pk := members(nodeOf(items).Properties)
	uiMap, _ := members(ui)
	var cols []string
	for _, k := range orderKeys(uiMap, pk) {
		if k == "id" {
			continue
		}
		cols = append(cols, k)
	}
	t := &printTable{}
	for _, c := range cols {
		label := nodeOf(pm[c]).Title
		if label == "" {
			label = c
		}
		t.Headers = append(t.Headers, label)
	}
	var rows []json.RawMessage
	_ = json.Unmarshal(val, &rows)
	for _, row := range rows {
		rm, _ := members(row)
		cells := make([]string, 0, len(cols))
		for _, c := range cols {
			cells = append(cells, scalarText(pm[c], uiMap[c], rm[c]))
		}
		t.Rows = append(t.Rows, cells)
	}
	return t
}

// scalarText は値を文字にする。真偽は はい・いいえ、配列は「、」でつなぐ。
// 添付（format: file-ref）は（添付ファイル）と書く。入れ子のオブジェクトは「見出し：値」を「、」でつなぐ。
func scalarText(schema, ui, val json.RawMessage) string {
	if len(val) == 0 {
		return ""
	}
	n := nodeOf(schema)
	switch firstByte(val) {
	case 'n':
		return ""
	case 't':
		return "はい"
	case 'f':
		return "いいえ"
	case '"':
		if n.Format == "file-ref" {
			return fileRefText
		}
		var s string
		_ = json.Unmarshal(val, &s)
		return s
	case '[':
		var items []json.RawMessage
		_ = json.Unmarshal(val, &items)
		uiMap, _ := members(ui)
		var parts []string
		for _, it := range items {
			if s := scalarText(n.Items, uiMap["items"], it); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "、")
	case '{':
		m, keys := members(val)
		props, pk := members(n.Properties)
		uiMap, _ := members(ui)
		if len(pk) > 0 {
			keys = pk
		}
		var parts []string
		for _, k := range orderKeys(uiMap, keys) {
			v, ok := m[k]
			if !ok {
				continue
			}
			label := nodeOf(props[k]).Title
			if label == "" {
				label = k
			}
			if s := scalarText(props[k], uiMap[k], v); s != "" {
				parts = append(parts, label+"："+s)
			}
		}
		return strings.Join(parts, "、")
	default:
		return strings.TrimSpace(string(val)) // 数
	}
}

func firstByte(raw json.RawMessage) byte {
	for _, b := range raw {
		if b != ' ' && b != '\t' && b != '\n' && b != '\r' {
			return b
		}
	}
	return 0
}

// RenderSubmissionHTML は入力フォーム型の提出を、印刷用の HTML にする（13-FR-25）。
// schema は様式の JSON Schema、uiSchema は同じ版の UI Schema（空なら並びは鍵の順）、data は提出内容。
func RenderSubmissionHTML(title string, schema, uiSchema, data json.RawMessage, meta PrintMeta) ([]byte, error) {
	if len(data) == 0 {
		data = json.RawMessage("{}")
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil || m == nil {
		return nil, ErrDraftInvalid
	}
	page := printPage{Title: title, Meta: metaRows(meta), Fields: renderFields(schema, uiSchema, m)}
	var buf bytes.Buffer
	if err := printTmpl.Execute(&buf, page); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func metaRows(m PrintMeta) []printMetaRow {
	var rows []printMetaRow
	add := func(k, v string) {
		if v != "" {
			rows = append(rows, printMetaRow{k, v})
		}
	}
	add("年度", m.FiscalYear)
	add("要件", m.Requirement)
	add("団体", m.Organization)
	add("参加", m.Participation)
	if m.Revision > 0 {
		add("版", fmt.Sprintf("第%d版", m.Revision))
	}
	if !m.SubmittedAt.IsZero() {
		add("提出日時", m.SubmittedAt.In(jst).Format("2006年1月2日 15:04"))
	}
	return rows
}

var printTmpl = template.Must(template.New("print").Parse(printHTML))

const printHTML = `<!DOCTYPE html>
<html lang="ja">
<head>
<meta charset="utf-8">
<title>{{.Title}}</title>
<style>
@page { size: A4; margin: 15mm 14mm; }
html, body { background: #fff; color: #000; }
body { font-family: "Noto Sans CJK JP", "Noto Sans JP", "Hiragino Sans", "Yu Gothic", sans-serif; font-size: 10.5pt; line-height: 1.6; margin: 0; }
h1 { font-size: 15pt; margin: 0 0 6pt; }
.meta { border: 1px solid #000; padding: 4pt 6pt; margin: 0 0 10pt; }
.meta dl { display: grid; grid-template-columns: max-content 1fr; gap: 2pt 10pt; margin: 0; }
.meta dt, .meta dd { margin: 0; }
dl.fields { margin: 0; }
dl.fields > dt { font-weight: bold; margin-top: 6pt; }
dl.fields > dd { margin: 2pt 0 0 0; white-space: pre-wrap; }
dl.fields dl.fields { margin-left: 12pt; }
table { border-collapse: collapse; width: 100%; margin-top: 2pt; }
th, td { border: 1px solid #000; padding: 3pt 5pt; vertical-align: top; text-align: left; }
tr { page-break-inside: avoid; }
footer { margin-top: 12pt; border-top: 1px solid #000; padding-top: 3pt; font-size: 9pt; }
</style>
</head>
<body>
<header>
<h1>{{.Title}}</h1>
<div class="meta"><dl>{{range .Meta}}<dt>{{.Key}}</dt><dd>{{.Value}}</dd>{{end}}</dl></div>
</header>
<main>{{template "fields" .Fields}}</main>
<footer>奈良高専祭 運営システムで出力</footer>
</body>
</html>
{{define "fields"}}<dl class="fields">{{range .}}<dt>{{.Label}}</dt><dd>{{if .Table}}<table><thead><tr>{{range .Table.Headers}}<th>{{.}}</th>{{end}}</tr></thead><tbody>{{range .Table.Rows}}<tr>{{range .}}<td>{{.}}</td>{{end}}</tr>{{end}}</tbody></table>{{else if .Children}}{{template "fields" .Children}}{{else}}{{.Text}}{{end}}</dd>{{end}}</dl>{{end}}`
