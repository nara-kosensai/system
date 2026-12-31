package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"html/template"
	"math/big"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/printlayout"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// 印刷の版面（UI Schema の ui:print。13-FR-27）から、紙の様式に合わせた HTML を作る。
// 版面に出てこない回答は、最後の「その他の項目」にまとめて出す（項目を足したときに、回答が黙って消えないように）。

// LoadAttachment は添付の名前と中身を返す。読めない・配れない添付は ok が偽。
type LoadAttachment func(ctx context.Context, id uuid.UUID) (FileContent, bool)

// PrintHistory は版面の reviews に出す、提出と審査の履歴。
type PrintHistory struct {
	Revisions  []PrintRevision
	Reviews    []PrintReview
	ApprovedAt *time.Time // 審査を終えて承認されているときだけ
}

// PrintRevision は改訂の番号と提出の時刻。
type PrintRevision struct {
	Number      int
	SubmittedAt time.Time
}

// PrintReview は一つの判断。Role は段の役割（審査の担当の key）、RoleName はその名前。
// 様式の審査欄は key か名前で段を選ぶ（新しい担当は key が uuid なので、様式には名前を書く）。
type PrintReview struct {
	RevisionNumber int
	Role           string
	RoleName       string
	Decision       string
	Reason         string
}

const (
	// maxPrintImages は貼る画像の合計の大きさの上限（base64 の前。超えた分は名前だけを出す）
	maxPrintImages = 24 << 20
	// printImageEdge は貼る画像の長い辺の上限（ピクセル）
	printImageEdge = 1600
)

// ---- 画面の形 ----

type sheetView struct {
	Title  string
	Meta   string
	Blocks []blockView
	Rest   []printField
}

type blockView struct {
	Type       string
	PageBreak  bool
	Text, Note string
	Lines      []lineView
	Widths     []float64
	Head, Rows []rowView
	RowHeight  float64
	MinHeight  float64
	PerRow     int
	Groups     []groupView
	Images     []imageView
	Reviews    []reviewRowView
	Labels     []string
	Approval   string
	ApprovedAt string
}

type lineView struct {
	Label, Marker, Text string
	Check, On           bool
}

type rowView []cellView

type cellView struct {
	Text    string
	Header  bool
	Small   bool
	Align   string
	Span    int
	Choices []choiceView
	Blank   bool // 斜線の空きマス
}

type choiceView struct {
	Label string
	On    bool
}

type groupView struct {
	Label      string
	Notes      []string
	LabelWidth float64
	Text       string
	Rows       [][]slotView
	RowHeight  float64
}

type slotView struct {
	No    string
	Must  bool
	Width float64
	Parts []partView
}

type partView struct {
	Label, Text string
	Width       float64
}

type imageView struct {
	Caption string
	Src     template.URL // 自分で作った data: の URL だけを入れる
	Name    string
}

type reviewRowView struct {
	No, Date string
	Cells    []string
}

// ---- 値 ----

// sheet は一つの提出を版面に入れるときの材料と、使った項目の記録。
type sheet struct {
	props   map[string]json.RawMessage
	ui      map[string]json.RawMessage
	data    map[string]json.RawMessage
	used    map[string]bool // 「項目」か「表の項目.列」
	hist    PrintHistory
	load    LoadAttachment
	ctx     context.Context
	imgSize int
}

func (s *sheet) schema(key string) (json.RawMessage, bool) {
	raw, ok := s.props[key]
	return raw, ok
}

// itemSchema は表の項目の、列の定義を返す（表でなければ nil）。
func (s *sheet) itemSchema(key string) map[string]json.RawMessage {
	raw, ok := s.schema(key)
	if !ok {
		return nil
	}
	m, _ := members(nodeOf(nodeOf(raw).Items).Properties)
	return m
}

func (s *sheet) items(key string) []map[string]json.RawMessage {
	var rows []map[string]json.RawMessage
	_ = json.Unmarshal(s.data[key], &rows)
	return rows
}

// text は項目の値を文字にする。「表の項目.列」は、全部の行の値を「、」でつなぐ。
func (s *sheet) text(ref string) string {
	key, sub, nested := strings.Cut(ref, ".")
	s.used[ref] = true
	raw, ok := s.schema(key)
	if !ok {
		return ""
	}
	if !nested {
		return scalarText(raw, s.ui[key], s.data[key])
	}
	cols := s.itemSchema(key)
	var parts []string
	for _, it := range s.items(key) {
		if t := cellText(cols, it, sub); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "、")
}

// cellText は表の一行の、列の値を文字にする。
func cellText(cols, item map[string]json.RawMessage, col string) string {
	raw, ok := cols[col]
	if !ok {
		return ""
	}
	return scalarText(raw, nil, item[col])
}

func (s *sheet) on(key string) bool {
	s.used[key] = true
	if _, ok := s.schema(key); !ok {
		return false
	}
	return string(bytes.TrimSpace(s.data[key])) == "true"
}

// choices は選択肢をすべて並べ、選んだものに印を付ける。選択肢にない値（「その他」など）は最後に足す。
func (s *sheet) choices(key string) []choiceView {
	s.used[key] = true
	raw, ok := s.schema(key)
	if !ok {
		return nil
	}
	var node struct {
		Enum  []string `json:"enum"`
		Items struct {
			Enum []string `json:"enum"`
		} `json:"items"`
	}
	_ = json.Unmarshal(raw, &node)
	opts := node.Enum
	if len(opts) == 0 {
		opts = node.Items.Enum
	}
	var picked []string
	if json.Unmarshal(s.data[key], &picked) != nil {
		var one string
		if json.Unmarshal(s.data[key], &one) == nil && one != "" {
			picked = []string{one}
		}
	}
	on := map[string]bool{}
	for _, p := range picked {
		on[p] = true
	}
	var out []choiceView
	for _, o := range opts {
		out = append(out, choiceView{Label: o, On: on[o]})
		delete(on, o)
	}
	for _, p := range picked {
		if on[p] {
			out = append(out, choiceView{Label: p, On: true})
			delete(on, p)
		}
	}
	return out
}

// sumOf は数の項目の合計。一つも数がなければ空。
func sumOf(keys []string, get func(string) string) string {
	total, found := new(big.Rat), false
	for _, k := range keys {
		if n, ok := new(big.Rat).SetString(get(k)); ok {
			total.Add(total, n)
			found = true
		}
	}
	if !found {
		return ""
	}
	return strings.TrimSuffix(strings.TrimRight(total.FloatString(3), "0"), ".")
}

// ---- 組み立て ----

func (s *sheet) rows(rows [][]printlayout.Cell, get func(string) string) []rowView {
	out := make([]rowView, 0, len(rows))
	for _, row := range rows {
		rv := make(rowView, 0, len(row))
		for _, c := range row {
			cv := cellView{Header: c.Header, Small: c.Small, Align: c.Align, Span: max(c.Span, 1)}
			if c.Choices != "" {
				cv.Choices = s.choices(c.Choices)
			}
			sum := ""
			if len(c.Sum) > 0 {
				sum = sumOf(c.Sum, get)
			}
			cv.Text = printlayout.Expand(c.Text, func(ref string) string {
				if ref == "=" {
					return sum
				}
				return get(ref)
			})
			rv = append(rv, cv)
		}
		out = append(out, rv)
	}
	return out
}

func (s *sheet) block(b printlayout.Block) blockView {
	v := blockView{Type: b.Type, PageBreak: b.PageBreak, Text: b.Text, Note: b.Note, Widths: b.Widths,
		RowHeight: b.RowHeight, MinHeight: b.MinHeight, PerRow: b.PerRow, Approval: b.Approval}
	switch b.Type {
	case printlayout.TypeNotes:
		for _, it := range b.Items {
			v.Lines = append(v.Lines, lineView{Text: it.Text})
		}
	case printlayout.TypeBox:
		v.Lines = s.boxLines(b.Items)
	case printlayout.TypePledges:
		for _, it := range b.Items {
			v.Lines = append(v.Lines, lineView{Check: true, On: s.on(it.Field), Text: printlayout.Expand(it.Text, s.text)})
		}
	case printlayout.TypeTable:
		v.Head = s.rows(b.Head, s.text)
		if b.Each == "" {
			v.Rows = s.rows(b.Rows, s.text)
			break
		}
		v.Rows = s.eachRows(b)
	case printlayout.TypeGrid:
		v.Groups = s.groups(b)
	case printlayout.TypeChecks:
		v.PerRow = orDefault(b.PerRow, 3)
		v.Rows = checkRows(s.choices(b.Field), v.PerRow)
	case printlayout.TypeImages:
		v.PerRow = orDefault(b.PerRow, 2)
		v.Images = s.images(b)
	case printlayout.TypeReviews:
		s.reviews(b, &v)
	}
	return v
}

func orDefault(n, def int) int {
	if n == 0 {
		return def
	}
	return n
}

// boxLines は枠の中の文を作る。{項目} がすべて空の行は出さない。
func (s *sheet) boxLines(items []printlayout.Item) []lineView {
	var out []lineView
	for _, it := range items {
		filled := false
		text := printlayout.Expand(it.Text, func(ref string) string {
			t := s.text(ref)
			filled = filled || t != ""
			return t
		})
		if len(printlayout.Refs(it.Text)) > 0 && !filled {
			continue
		}
		out = append(out, lineView{Label: it.Label, Marker: it.Marker, Text: text})
	}
	return out
}

// eachRows は表の項目の行ごとに rows を繰り返す。{列} は行の値、{#} は行の番号。
func (s *sheet) eachRows(b printlayout.Block) []rowView {
	cols, items := s.itemSchema(b.Each), s.items(b.Each)
	var out []rowView
	for i := 0; i < max(len(items), b.Min); i++ {
		var item map[string]json.RawMessage
		if i < len(items) {
			item = items[i]
		}
		out = append(out, s.rows(b.Rows, func(ref string) string {
			if ref == "#" {
				return strconv.Itoa(i + 1)
			}
			s.used[b.Each+"."+ref] = true
			return cellText(cols, item, ref)
		})...)
	}
	return out
}

func (s *sheet) groups(b printlayout.Block) []groupView {
	per := orDefault(b.PerRow, 3)
	var out []groupView
	for _, g := range b.Groups {
		gv := groupView{Label: g.Label, Notes: g.Notes, LabelWidth: b.LabelWidth, RowHeight: b.RowHeight}
		if g.Field == "" {
			gv.Text = printlayout.Expand(g.Text, s.text)
			out = append(out, gv)
			continue
		}
		cols, items := s.itemSchema(g.Field), s.items(g.Field)
		// 最後の行まで埋まるように、マスの数を横の数の倍数にする
		n := max(len(items), g.Slots, 1)
		n = (n + per - 1) / per * per
		var slots []slotView
		for i := 0; i < n; i++ {
			var item map[string]json.RawMessage
			if i < len(items) {
				item = items[i]
			}
			sv := slotView{No: strconv.Itoa(i + 1), Width: 100 / float64(per)}
			if i < g.Required && i < 20 {
				sv.No, sv.Must = string(rune('①'+i)), true
			}
			for _, c := range b.Columns {
				s.used[g.Field+"."+c.Key] = true
				sv.Parts = append(sv.Parts, partView{Label: c.Label, Width: c.Width, Text: cellText(cols, item, c.Key)})
			}
			slots = append(slots, sv)
		}
		gv.Rows = chunk(slots, per)
		out = append(out, gv)
	}
	return out
}

// checkRows は選択肢を横に per 個ずつ並べる。最後の行の空きは斜線にする。
func checkRows(cs []choiceView, per int) []rowView {
	var out []rowView
	for _, group := range chunk(cs, per) {
		var row rowView
		for _, c := range group {
			row = append(row, cellView{Choices: []choiceView{c}, Span: 1})
		}
		for len(row) < per {
			row = append(row, cellView{Blank: true, Span: 1})
		}
		out = append(out, row)
	}
	return out
}

// images は添付の画像を貼る。画像でないもの（PDF など）と、読めない添付は、名前だけを出す。
func (s *sheet) images(b printlayout.Block) []imageView {
	raw, ok := s.schema(b.Field)
	if !ok {
		return nil
	}
	add := func(val json.RawMessage, caption string) imageView {
		iv := imageView{Caption: caption}
		var ref string
		_ = json.Unmarshal(val, &ref)
		id, err := uuid.Parse(ref)
		if err != nil || s.load == nil {
			iv.Name = fileRefText
			return iv
		}
		f, ok := s.load(s.ctx, id)
		if !ok || f.Encrypted {
			iv.Name = fileRefText
			return iv
		}
		iv.Name = f.Name
		data, mime := printImage(f.Data)
		if mime == "" || s.imgSize+len(data) > maxPrintImages {
			return iv
		}
		s.imgSize += len(data)
		iv.Src = template.URL("data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)) // #nosec G203 -- 種類は printImage が決めた画像だけ
		return iv
	}
	if b.File == "" {
		s.used[b.Field] = true
		if len(s.data[b.Field]) == 0 {
			return nil
		}
		return []imageView{add(s.data[b.Field], nodeOf(raw).Title)}
	}
	cols := s.itemSchema(b.Field)
	s.used[b.Field+"."+b.File] = true
	for _, ref := range printlayout.Refs(b.Caption) {
		s.used[b.Field+"."+ref] = true
	}
	var out []imageView
	for i, item := range s.items(b.Field) {
		caption := printlayout.Expand(b.Caption, func(ref string) string {
			if ref == "#" {
				return strconv.Itoa(i + 1)
			}
			return cellText(cols, item, ref)
		})
		if _, ok := cols[b.File]; !ok || len(item[b.File]) == 0 {
			out = append(out, imageView{Caption: caption})
			continue
		}
		out = append(out, add(item[b.File], caption))
	}
	return out
}

// printImage は PDF に貼る画像を返す。大きい写真は縮める。Chromium が出せない種類なら mime は空。
func printImage(data []byte) (out []byte, mime string) {
	mime = http.DetectContentType(data)
	switch mime {
	case "image/png", "image/jpeg":
		if small, ok := shrinkImage(data, printImageEdge); ok {
			return small, "image/jpeg"
		}
		return data, mime
	case "image/webp":
		return data, mime
	}
	return nil, ""
}

// reviews は提出ごとの行に、段の役割ごとのコメントを入れる。審査者の名前は出さない。
func (s *sheet) reviews(b printlayout.Block, v *blockView) {
	for _, c := range b.Columns {
		v.Labels = append(v.Labels, c.Label)
	}
	for i := 0; i < max(len(s.hist.Revisions), b.Min); i++ {
		row := reviewRowView{No: strconv.Itoa(i + 1), Cells: make([]string, len(b.Columns))}
		if i < len(s.hist.Revisions) {
			rev := s.hist.Revisions[i]
			row.Date = rev.SubmittedAt.In(jst).Format("1/2")
			for j, c := range b.Columns {
				row.Cells[j] = s.reviewText(rev.Number, c.Roles)
			}
		}
		v.Reviews = append(v.Reviews, row)
	}
	if s.hist.ApprovedAt != nil {
		v.ApprovedAt = s.hist.ApprovedAt.In(jst).Format("2006年1月2日")
	}
}

// decisionLabels は用紙に出す判断の名前。ほかの判断（取り消しの依頼など）は出さない。
var decisionLabels = map[string]string{
	domain.DecisionApprove: "承認",
	domain.DecisionReturn:  "差し戻し",
	domain.DecisionReject:  "却下",
}

func (s *sheet) reviewText(revision int, roles []string) string {
	var parts []string
	for _, r := range s.hist.Reviews {
		label, ok := decisionLabels[r.Decision]
		if !ok || r.RevisionNumber != revision {
			continue
		}
		for _, role := range roles {
			if role != r.Role && (r.RoleName == "" || role != r.RoleName) {
				continue
			}
			if r.Reason != "" {
				label += "：" + r.Reason
			}
			parts = append(parts, label)
			break
		}
	}
	return strings.Join(parts, "\n")
}

// rest は版面で使わなかった項目のうち、回答のあるものを返す。
func (s *sheet) rest(schema, ui json.RawMessage) []printField {
	left := map[string]json.RawMessage{}
	for key, val := range s.data {
		raw, ok := s.schema(key)
		if !ok || s.covered(key) || scalarText(raw, s.ui[key], val) == "" {
			continue
		}
		left[key] = val
	}
	var out []printField
	for _, f := range renderFields(schema, ui, left) {
		if f.Text != "" || f.Table != nil || len(f.Children) > 0 {
			out = append(out, f)
		}
	}
	return out
}

// covered は項目が版面に出ているかを返す。表の項目は、すべての列が出ているときだけ。
func (s *sheet) covered(key string) bool {
	if s.used[key] {
		return true
	}
	cols := s.itemSchema(key)
	if len(cols) == 0 {
		return false
	}
	for col := range cols {
		if col != "id" && !s.used[key+"."+col] {
			return false
		}
	}
	return true
}

// RenderLayoutHTML は提出を、版面（ui:print）に合わせた印刷用の HTML にする（13-FR-27）。
// load は画像を貼るための添付の読み出し（nil なら画像は貼らない）。
func RenderLayoutHTML(ctx context.Context, l *printlayout.Layout, schema, uiSchema, data json.RawMessage, meta PrintMeta, hist PrintHistory, load LoadAttachment) ([]byte, error) {
	if len(data) == 0 {
		data = json.RawMessage("{}")
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil || m == nil {
		return nil, ErrDraftInvalid
	}
	props, _ := members(nodeOf(schema).Properties)
	ui, _ := members(uiSchema)
	sort.Slice(hist.Revisions, func(i, j int) bool { return hist.Revisions[i].Number < hist.Revisions[j].Number })
	s := &sheet{props: props, ui: ui, data: m, used: map[string]bool{}, hist: hist, load: load, ctx: ctx}
	v := sheetView{Title: l.Title, Meta: sheetMeta(meta)}
	if v.Title == "" {
		v.Title = meta.Requirement
	}
	for _, b := range l.Blocks {
		v.Blocks = append(v.Blocks, s.block(b))
	}
	v.Rest = s.rest(schema, uiSchema)
	var buf bytes.Buffer
	if err := sheetTmpl.Execute(&buf, v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// sheetMeta は用紙の右上に出す、どの提出かの一行。
func sheetMeta(m PrintMeta) string {
	var parts []string
	if m.FiscalYear != "" {
		parts = append(parts, m.FiscalYear)
	}
	if m.Revision > 0 {
		parts = append(parts, "第"+strconv.Itoa(m.Revision)+"版")
	}
	if !m.SubmittedAt.IsZero() {
		parts = append(parts, m.SubmittedAt.In(jst).Format("2006年1月2日 15:04")+" 提出")
	}
	return strings.Join(parts, "　")
}

var sheetTmpl = template.Must(template.Must(template.New("sheet").Parse(sheetHTML)).New("fields").Parse(
	`<dl class="rest">{{range .}}<dt>{{.Label}}</dt><dd>{{if .Table}}<table><thead><tr>{{range .Table.Headers}}<th>{{.}}</th>{{end}}</tr></thead><tbody>{{range .Table.Rows}}<tr>{{range .}}<td>{{.}}</td>{{end}}</tr>{{end}}</tbody></table>{{else if .Children}}{{template "fields" .Children}}{{else}}{{.Text}}{{end}}</dd>{{end}}</dl>`)).Lookup("sheet")

// チェックの印は書体に頼らず、図形で描く
const sheetHTML = `{{define "check"}}<svg class="cb" viewBox="0 0 10 10" role="img" aria-label="{{if .}}選択{{else}}未選択{{end}}"><rect x=".6" y=".6" width="8.8" height="8.8"/>{{if .}}<path d="M1 1 9 9M9 1 1 9"/>{{end}}</svg>{{end}}<!DOCTYPE html>
<html lang="ja">
<head>
<meta charset="utf-8">
<title>{{.Title}}</title>
<style>
@page { size: A4; margin: 11mm 11mm 13mm; @bottom-center { content: counter(page) " / " counter(pages); font-size: 8pt; } }
html, body { background: #fff; color: #000; }
body { font-family: "Noto Sans CJK JP", "Noto Sans JP", "Hiragino Sans", "Yu Gothic", sans-serif; font-size: 10pt; line-height: 1.35; margin: 0; padding: 0 .4mm; }
.meta { text-align: right; font-size: 7.5pt; margin: 0; }
h1 { font-size: 19pt; font-weight: normal; text-align: center; margin: 0 0 1mm; }
h2 { font-size: 11pt; font-weight: normal; margin: 3mm 0 .4mm; line-height: 1.25; break-after: avoid; }
h2 small { font-size: 7.5pt; }
.break { break-before: page; }
ul.notes { list-style: none; margin: 1mm 0 .6mm; padding: 0 0 0 4mm; font-size: 7.5pt; line-height: 1.25; break-inside: avoid; break-after: avoid; }
section:has(> h2) + section > ul.notes { margin-top: 0; }
ul.notes li { padding-left: 1em; text-indent: -1em; }
table { border-collapse: collapse; width: 100%; table-layout: fixed; }
table.sheet { border: .45mm solid #000; }
td, th { border: .2mm solid #000; padding: .5mm 1mm; font-weight: normal; text-align: left; overflow-wrap: anywhere; white-space: pre-wrap; }
tr, .labeled .group { break-inside: avoid; }
thead { display: table-header-group; }
.center, th { text-align: center; }
.right { text-align: right; }
.small { font-size: 7.5pt; }
.blank { background: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 100 100' preserveAspectRatio='none'%3E%3Cpath d='M0 100L100 0' stroke='%23000' vector-effect='non-scaling-stroke'/%3E%3C/svg%3E") 0 0 / 100% 100% no-repeat; }
.cb { width: .85em; height: .85em; vertical-align: -.08em; margin-right: .15em; }
.cb rect, .cb path { fill: none; stroke: #000; stroke-width: .8; }
.choices { display: flex; justify-content: space-around; flex-wrap: wrap; }
.grid { border: .45mm solid #000; }
.group { display: flex; border-top: .2mm solid #000; }
.labeled .group { border-top-width: .45mm; }
.grid .group:first-child { border-top: 0; }
.glabel { box-sizing: border-box; flex: none; border-right: .45mm solid #000; padding: .5mm 1mm; line-height: 1.25; display: flex; flex-direction: column; justify-content: center; text-align: center; }
.glabel ul { list-style: none; margin: .5mm 0 0; padding: 0; text-align: left; font-size: 7pt; line-height: 1.25; }
.glabel li { padding-left: 1em; text-indent: -1em; }
.gbody { flex: 1; min-width: 0; }
.gtext { display: flex; align-items: center; padding: 1mm 3mm; white-space: pre-wrap; }
.slots { display: flex; border-top: .2mm solid #000; break-inside: avoid; }
.slots:first-child { border-top: 0; }
.slot { box-sizing: border-box; display: flex; border-left: .45mm solid #000; min-width: 0; }
.slot:first-child { border-left: 0; }
.no { flex: none; width: 6mm; display: flex; align-items: center; justify-content: center; }
.part { box-sizing: border-box; min-width: 0; border-left: .2mm solid #000; padding: .2mm .8mm .2mm; line-height: 1.25; overflow-wrap: anywhere; }
.part small { display: block; font-size: 5pt; line-height: 1.15; white-space: nowrap; }
.part.wide { flex: 1; }
.box { border: .45mm solid #000; padding: 1mm 2mm; font-size: 8.5pt; line-height: 1.45; -webkit-box-decoration-break: clone; box-decoration-break: clone; }
.box .label { margin-top: 1.5mm; break-after: avoid; }
.box .label:first-child { margin-top: 0; }
.line { display: flex; }
.line .marker { flex: none; width: 1.8em; }
.line .t { min-width: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
.pledge { margin: 2mm 4mm; font-size: 9pt; break-inside: avoid; }
.images { display: grid; gap: 3mm; margin: 1mm 4mm; }
.images figure { margin: 0; break-inside: avoid; border: .2mm solid #000; padding: 1.5mm; }
.images img { display: block; max-width: 100%; max-height: 110mm; margin: 0 auto; }
.images figcaption { font-size: 8.5pt; margin-bottom: 1mm; overflow-wrap: anywhere; }
.reviews { display: flex; gap: 4mm; align-items: stretch; break-inside: avoid; }
.reviews .main { flex: 1; min-width: 0; }
.reviews .main td { height: 9mm; }
.reviews .ok { box-sizing: border-box; flex: none; width: 38mm; border: .45mm solid #000; text-align: center; display: flex; flex-direction: column; }
.reviews .ok .h { border-bottom: .45mm solid #000; padding: .5mm; }
.reviews .ok .v { flex: 1; display: flex; align-items: center; justify-content: center; white-space: pre-line; }
dl.rest { margin: 0 4mm; font-size: 9pt; }
dl.rest > dt { font-weight: bold; margin-top: 1.5mm; }
dl.rest > dd { margin: 0; white-space: pre-wrap; }
</style>
</head>
<body>
{{if .Meta}}<p class="meta">{{.Meta}}</p>{{end}}
<h1>{{.Title}}</h1>
{{range .Blocks}}<section{{if .PageBreak}} class="break"{{end}}>
{{- if eq .Type "heading"}}<h2>■{{.Text}}{{if .Note}} <small>{{.Note}}</small>{{end}}</h2>
{{- else if eq .Type "notes"}}<ul class="notes">{{range .Lines}}<li>・{{.Text}}</li>{{end}}</ul>
{{- else if or (eq .Type "table") (eq .Type "checks")}}{{$h := .RowHeight}}<table class="sheet">{{if .Widths}}<colgroup>{{range .Widths}}<col style="width: {{.}}%">{{end}}</colgroup>{{end}}
{{- if .Head}}<thead>{{range .Head}}<tr>{{template "cells" .}}</tr>{{end}}</thead>{{end}}<tbody>{{range .Rows}}<tr{{if $h}} style="height: {{$h}}mm"{{end}}>{{template "cells" .}}</tr>{{end}}</tbody></table>
{{- else if eq .Type "grid"}}<div class="grid{{range $i, $g := .Groups}}{{if and (eq $i 0) $g.Label}} labeled{{end}}{{end}}">{{range .Groups}}{{$g := .}}<div class="group">
{{- if .Label}}<div class="glabel" style="width: {{if .LabelWidth}}{{.LabelWidth}}{{else}}20{{end}}%"><div>{{.Label}}</div>{{if .Notes}}<ul>{{range .Notes}}<li>・{{.}}</li>{{end}}</ul>{{end}}</div>{{end}}
{{- if .Rows}}<div class="gbody">{{range .Rows}}<div class="slots">{{range .}}<div class="slot" style="width: {{.Width}}%{{if $g.RowHeight}}; min-height: {{$g.RowHeight}}mm{{end}}"><div class="no">{{.No}}</div>{{range .Parts}}<div class="part{{if not .Width}} wide{{end}}"{{if .Width}} style="width: {{.Width}}%"{{end}}><small>{{.Label}}</small>{{.Text}}</div>{{end}}</div>{{end}}</div>{{end}}</div>
{{- else}}<div class="gbody gtext">{{.Text}}</div>{{end}}</div>{{end}}</div>
{{- else if eq .Type "box"}}<div class="box"{{if .MinHeight}} style="min-height: {{.MinHeight}}mm"{{end}}>{{range .Lines}}{{if .Label}}<div class="label">{{.Label}}</div>{{end}}<div class="line">{{if .Marker}}<span class="marker">{{.Marker}}</span>{{end}}<span class="t">{{.Text}}</span></div>{{end}}</div>
{{- else if eq .Type "pledges"}}{{range .Lines}}<p class="pledge">{{template "check" .On}}{{.Text}}</p>{{end}}
{{- else if eq .Type "images"}}<div class="images" style="grid-template-columns: repeat({{.PerRow}}, minmax(0, 1fr))">{{range .Images}}<figure>{{if .Caption}}<figcaption>{{.Caption}}</figcaption>{{end}}{{if .Src}}<img src="{{.Src}}" alt="{{.Name}}">{{else}}<span class="small">{{.Name}}</span>{{end}}</figure>{{end}}</div>
{{- else if eq .Type "reviews"}}<div class="reviews"><div class="main"><table class="sheet"><colgroup><col style="width: 6mm"><col style="width: 16mm">{{range .Labels}}<col>{{end}}</colgroup><thead><tr><th></th><th>提出日</th>{{range .Labels}}<th>{{.}}</th>{{end}}</tr></thead><tbody>{{range .Reviews}}<tr><td class="center">{{.No}}</td><td class="center">{{.Date}}</td>{{range .Cells}}<td class="small">{{.}}</td>{{end}}</tr>{{end}}</tbody></table></div>
{{- if .Approval}}<div class="ok"><div class="h">{{.Approval}}</div><div class="v">{{if .ApprovedAt}}承認
{{.ApprovedAt}}{{end}}</div></div>{{end}}</div>
{{- end}}</section>
{{end}}
{{- if .Rest}}<section><h2>■その他の項目</h2>{{template "fields" .Rest}}</section>{{end}}
</body>
</html>
{{define "cells"}}{{range .}}{{if .Header}}<th{{else}}<td{{end}} class="{{.Align}}{{if .Small}} small{{end}}{{if .Blank}} blank{{end}}"{{if gt .Span 1}} colspan="{{.Span}}"{{end}}>{{if .Choices}}{{if .Text}}{{.Text}}{{end}}{{if eq (len .Choices) 1}}{{range .Choices}}{{template "check" .On}}{{.Label}}{{end}}{{else}}<div class="choices">{{range .Choices}}<span>{{template "check" .On}}{{.Label}}</span>{{end}}</div>{{end}}{{else}}{{.Text}}{{end}}{{if .Header}}</th>{{else}}</td>{{end}}{{end}}{{end}}`
