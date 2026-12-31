package domain

import (
	"encoding/json"
	"sort"
	"strconv"
)

// Tally は一つの項目の集計（11-FR-76）。
// 選択・段階評価・文字列は件数（割合は呼ぶ側で出す）、数値は合計と件数（平均は呼ぶ側で出す）、
// 自由記述の一覧（Texts）は項目の型だけでは判別できないため、まだ埋めない（回答者は出さない。11-FR-77）。
type Tally struct {
	Field   string         `json:"field"`
	Counts  map[string]int `json:"counts,omitempty"`  // 値 → 件数
	Sum     float64        `json:"sum,omitempty"`     // 数値の合計
	Numbers int            `json:"numbers,omitempty"` // 数値の件数
	Texts   []string       `json:"texts,omitempty"`   // 自由記述の一覧
	Answers int            `json:"answers"`           // この項目に答えた人数
}

// FieldKinds は様式の項目の集計の決まり（様式の定義と画面の定義から決める）。
type FieldKinds struct {
	FreeText map[string]bool // 自由記述（一覧にする。11-FR-74）
	Rating   map[string]bool // 段階評価（ui:widget = rating の整数。件数にする。11-FR-74・76）
}

// FieldKindsOf は様式の定義（JSON Schema）と画面の定義（UI Schema）から、項目の集計の決まりを集める。
// 自由記述: 文字列の項目で、選択肢（enum・const・oneOf・anyOf）も添付（file-ref）もないもの。
// 段階評価: 数値の項目で、画面の定義の ui:widget が rating のもの。ほかの数値は合計と平均にする。
func FieldKindsOf(schema, ui json.RawMessage) (FieldKinds, error) {
	out := FieldKinds{FreeText: map[string]bool{}, Rating: map[string]bool{}}
	if len(schema) == 0 {
		return out, nil
	}
	var root struct {
		Properties map[string]map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(schema, &root); err != nil {
		return out, err
	}
	// 画面の定義には ui:order（配列）も入るので、項目ごとに読む
	var uiRoot map[string]json.RawMessage
	if len(ui) > 0 {
		if err := json.Unmarshal(ui, &uiRoot); err != nil {
			return out, err
		}
	}
	for name, p := range root.Properties {
		if p["type"] == "integer" || p["type"] == "number" {
			if widgetOf(uiRoot[name]) == "rating" {
				out.Rating[name] = true
			}
			continue
		}
		if p["type"] != "string" || p["format"] == "file-ref" {
			continue
		}
		if _, ok := p["enum"]; ok {
			continue
		}
		if _, ok := p["const"]; ok {
			continue
		}
		if _, ok := p["oneOf"]; ok {
			continue
		}
		if _, ok := p["anyOf"]; ok {
			continue
		}
		out.FreeText[name] = true
	}
	return out, nil
}

// widgetOf は画面の定義の一つの項目の ui:widget（オブジェクトでなければ空）。
func widgetOf(raw json.RawMessage) string {
	var node map[string]any
	if len(raw) == 0 || json.Unmarshal(raw, &node) != nil {
		return ""
	}
	w, _ := node["ui:widget"].(string)
	return w
}

// Aggregate は回答（改訂のデータ）の集まりを項目ごとに集計する。
// 文字列と段階評価は選択肢の件数として数え、ほかの数値は合計と件数にする。自由記述（kinds.FreeText）は一覧に入れる（件数には入れない）。
func Aggregate(answers []json.RawMessage, kinds FieldKinds) ([]Tally, error) {
	byField := map[string]*Tally{}
	for _, raw := range answers {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
		for field, v := range m {
			t := byField[field]
			if t == nil {
				t = &Tally{Field: field, Counts: map[string]int{}}
				byField[field] = t
			}
			switch x := v.(type) {
			case nil:
				continue
			case float64:
				if kinds.Rating[field] {
					t.Counts[strconv.FormatFloat(x, 'f', -1, 64)]++
					break
				}
				t.Sum += x
				t.Numbers++
			case string:
				if x == "" {
					continue
				}
				if kinds.FreeText[field] {
					t.Texts = append(t.Texts, x)
				} else {
					t.Counts[x]++
				}
			case bool:
				if x {
					t.Counts["true"]++
				} else {
					t.Counts["false"]++
				}
			case []any:
				for _, e := range x {
					if s, ok := e.(string); ok {
						t.Counts[s]++
					}
				}
			default:
				continue
			}
			t.Answers++
		}
	}
	out := make([]Tally, 0, len(byField))
	for _, t := range byField {
		if len(t.Counts) == 0 {
			t.Counts = nil
		}
		if len(t.Texts) == 0 {
			t.Texts = nil
		}
		out = append(out, *t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Field < out[j].Field })
	return out, nil
}
