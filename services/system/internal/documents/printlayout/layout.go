// Package printlayout は様式の印刷の版面（UI Schema の ui:print。SPEC-13 13-FR-27）の定義を読む。
// 版面は紙の様式の見た目（見出し・表・マス目・チェック欄など）を、部品の並びで表す。組み立ては submission/app が行う。
package printlayout

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
)

// Key は UI Schema の中で版面を書く鍵。
const Key = "ui:print"

// ErrInvalid は版面の定義が決まりに合わないとき。
var ErrInvalid = errors.New("documents: the print layout (ui:print) is invalid")

// 部品の種類
const (
	TypeHeading = "heading" // 見出し（■ 団体名）
	TypeNotes   = "notes"   // 注意書きの箇条書き
	TypeTable   = "table"   // 自由な表。each があれば、表の項目の行ごとに rows を繰り返す
	TypeGrid    = "grid"    // 番号つきのマス目（構成員・購入材料など）
	TypeChecks  = "checks"  // 選択肢のチェックの表
	TypeBox     = "box"     // 長い文章の枠
	TypePledges = "pledges" // 宣誓（チェックと文）
	TypeImages  = "images"  // 添付の画像を貼る欄
	TypeReviews = "reviews" // 提出日と審査のコメントの表
)

// 部品の数の上限（大きすぎる版面で PDF の変換を止めないため）
const (
	maxBlocks = 100
	maxRows   = 100
	maxPerRow = 6
	maxHeight = 250 // mm（A4 の縦に収まる高さ）
)

// Layout は版面の全体。
type Layout struct {
	Title  string  `json:"title"` // 書類の表題。空なら要件の名前
	Blocks []Block `json:"blocks"`
}

// Block は部品の一つ。使う項目は Type で決まる。
type Block struct {
	Type      string `json:"type"`
	PageBreak bool   `json:"pageBreak"` // この部品の前で改ページする

	Text  string   `json:"text"`  // heading の見出し
	Note  string   `json:"note"`  // heading の横の小さな文
	Items []Item   `json:"items"` // notes・box・pledges の中身
	Field string   `json:"field"` // checks・images の項目
	Head  [][]Cell `json:"head"`  // table の見出しの行
	Rows  [][]Cell `json:"rows"`  // table の行
	Each  string   `json:"each"`  // table の行を繰り返す、表の項目
	Min   int      `json:"min"`   // each の最小の行数（足りない分は空の行）

	Widths     []float64 `json:"widths"`     // table の列の幅（%）
	RowHeight  float64   `json:"rowHeight"`  // table・grid の行の最小の高さ（mm）
	MinHeight  float64   `json:"minHeight"`  // box の最小の高さ（mm）
	PerRow     int       `json:"perRow"`     // grid・checks・images の横の数
	LabelWidth float64   `json:"labelWidth"` // grid の左の見出しの幅（%）
	Columns    []Column  `json:"columns"`    // grid のマスの中の列、reviews のコメントの列
	Groups     []Group   `json:"groups"`     // grid の組
	Caption    string    `json:"caption"`    // images の説明（{項目} を使える）
	File       string    `json:"file"`       // images の表の項目の中の、添付の項目
	Approval   string    `json:"approval"`   // reviews の許可の欄の見出し
}

// Item は箇条書き・枠・宣誓の一つ。文字列だけでも書ける。
type Item struct {
	Text   string `json:"text"`
	Label  string `json:"label"`  // box の小見出し
	Marker string `json:"marker"` // box の行頭の印（①など）
	Field  string `json:"field"`  // pledges のチェックの項目
}

// UnmarshalJSON は文字列だけの書き方（"注意書き"）も受け付ける。
func (i *Item) UnmarshalJSON(raw []byte) error {
	if len(raw) > 0 && raw[0] == '"' {
		return json.Unmarshal(raw, &i.Text)
	}
	type plain Item
	return strict(raw, (*plain)(i))
}

// Cell は表のマス。Text の {項目} は値に置き換わる。
type Cell struct {
	Text    string   `json:"text"`
	Header  bool     `json:"header"`
	Align   string   `json:"align"`   // left（既定）・center・right
	Span    int      `json:"span"`    // 横につなぐ数
	Choices string   `json:"choices"` // 選択肢の項目。すべての選択肢をチェックつきで並べる
	Sum     []string `json:"sum"`     // 数の項目の合計。Text の {=} に入る
	Small   bool     `json:"small"`
}

// Column は grid のマスの中の列（Key）と、reviews のコメントの列（Roles）。
type Column struct {
	Key   string   `json:"key"`
	Label string   `json:"label"`
	Width float64  `json:"width"` // マスの中の幅（%）
	Roles []string `json:"roles"` // この列に出す審査プロセスの役割
}

// Group は grid の組（販売従事者など）。Field が空なら Text の一行だけを出す。
type Group struct {
	Label    string   `json:"label"`
	Notes    []string `json:"notes"`
	Field    string   `json:"field"`
	Slots    int      `json:"slots"`    // 最小のマスの数
	Required int      `json:"required"` // 番号を丸で囲む数（必ず書くマス）
	Text     string   `json:"text"`
}

// placeholder は {項目}・{表の項目.列}・{#}（行の番号）・{=}（合計）。
var placeholder = regexp.MustCompile(`\{([^{}]+)\}`)

// Refs は文の中の {項目} の名前を返す。
func Refs(text string) []string {
	var out []string
	for _, m := range placeholder.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}

// Expand は文の中の {項目} を get の値に置き換える。
func Expand(text string, get func(ref string) string) string {
	return placeholder.ReplaceAllStringFunc(text, func(m string) string { return get(m[1 : len(m)-1]) })
}

// FromUISchema は UI Schema から版面を読む。ui:print がなければ nil を返す。
// 知らない鍵・知らない部品・大きすぎる数は ErrInvalid（書き間違いに、保存のときに気づけるように）。
func FromUISchema(ui json.RawMessage) (*Layout, error) {
	var doc map[string]json.RawMessage
	if len(ui) == 0 || json.Unmarshal(ui, &doc) != nil {
		return nil, nil
	}
	raw, ok := doc[Key]
	if !ok {
		return nil, nil
	}
	var l Layout
	if err := strict(raw, &l); err != nil {
		return nil, fmt.Errorf("%w: %s", ErrInvalid, err.Error())
	}
	if err := l.check(); err != nil {
		return nil, fmt.Errorf("%w: %s", ErrInvalid, err.Error())
	}
	return &l, nil
}

func strict(raw []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func (l *Layout) check() error {
	if len(l.Blocks) == 0 || len(l.Blocks) > maxBlocks {
		return fmt.Errorf("blocks must have 1 to %d items", maxBlocks)
	}
	for i, b := range l.Blocks {
		if err := b.check(); err != nil {
			return fmt.Errorf("block %d (%s): %w", i+1, b.Type, err)
		}
	}
	return nil
}

func (b *Block) check() error {
	if b.Min < 0 || b.Min > maxRows || b.PerRow < 0 || b.PerRow > maxPerRow {
		return errors.New("min or perRow is out of range")
	}
	for _, h := range []float64{b.RowHeight, b.MinHeight} {
		if h < 0 || h > maxHeight {
			return errors.New("the height is out of range")
		}
	}
	widths := append([]float64{b.LabelWidth}, b.Widths...)
	for _, c := range b.Columns {
		widths = append(widths, c.Width)
	}
	for _, w := range widths {
		if w < 0 || w > 100 {
			return errors.New("widths must be 0 to 100")
		}
	}
	for _, row := range append(append([][]Cell{}, b.Head...), b.Rows...) {
		for _, c := range row {
			if c.Span < 0 || c.Span > 20 {
				return errors.New("span is out of range")
			}
			switch c.Align {
			case "", "left", "center", "right":
			default:
				return errors.New("align must be left, center or right")
			}
		}
	}
	switch b.Type {
	case TypeHeading:
		return need(b.Text != "", "text")
	case TypeNotes, TypeBox:
		return need(len(b.Items) > 0, "items")
	case TypePledges:
		for _, it := range b.Items {
			if it.Field == "" {
				return errors.New("every item needs field")
			}
		}
		return need(len(b.Items) > 0, "items")
	case TypeTable:
		return need(len(b.Rows) > 0, "rows")
	case TypeGrid:
		for _, g := range b.Groups {
			if g.Slots < 0 || g.Slots > maxRows || g.Required < 0 {
				return errors.New("slots or required is out of range")
			}
		}
		return need(len(b.Groups) > 0 && len(b.Columns) > 0, "groups and columns")
	case TypeChecks, TypeImages:
		return need(b.Field != "", "field")
	case TypeReviews:
		return need(len(b.Columns) > 0, "columns")
	}
	return errors.New("unknown block type")
}

func need(ok bool, what string) error {
	if !ok {
		return errors.New(what + " is required")
	}
	return nil
}
