package app

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"

	"github.com/google/uuid"
)

// TargetOption は対象の選択肢の一つ（フォームの答えで絞る値）。
type TargetOption struct {
	Value string
	Label string
}

// TargetField は条件に使える追加項目（選択・複数選択・はい/いいえ）。Kind は参加の種類。
type TargetField struct {
	Kind    string
	Key     string
	Title   string
	Options []TargetOption
}

// TargetOptions は配信・フォームの対象の選択肢。
type TargetOptions struct {
	Participations []ParticipationRef
	Fields         []TargetField
}

// TargetOptions は年度の参加と、条件に使える追加項目を返す（12-FR-30・11-FR-10）。管理者とその年度のスタッフだけ。
func (a *Announcements) TargetOptions(ctx context.Context, actor Actor, fiscalYearID uuid.UUID) (TargetOptions, error) {
	if err := a.checkStaff(ctx, actor, fiscalYearID); err != nil {
		return TargetOptions{}, err
	}
	ps, err := a.Store.TargetParticipations(ctx, fiscalYearID)
	if err != nil {
		return TargetOptions{}, err
	}
	schemas, err := a.Store.ExtraSchemas(ctx, fiscalYearID)
	if err != nil {
		return TargetOptions{}, err
	}
	out := TargetOptions{Participations: ps}
	for _, s := range schemas {
		fs, err := targetFields(s)
		if err != nil {
			return TargetOptions{}, err
		}
		out.Fields = append(out.Fields, fs...)
	}
	return out, nil
}

// targetFields は、定義の項目のうち条件に使えるもの（トップレベルの選択・複数選択・はい/いいえ）を並べる。
// 選択肢の書き方はフォーム（web の optionsOf）に合わせる。表示名は ui_schema の ui:title・ui:enumNames を優先する。
func targetFields(s ExtraSchema) ([]TargetField, error) {
	var schema struct {
		Properties map[string]map[string]any `json:"properties"`
		Order      []string                  `json:"ui:order"`
	}
	if err := json.Unmarshal(s.Schema, &schema); err != nil {
		return nil, err
	}
	var ui map[string]any
	if len(s.UISchema) > 0 {
		if err := json.Unmarshal(s.UISchema, &ui); err != nil {
			return nil, err
		}
	}
	keys := orderedKeys(schema.Properties, ui)
	var out []TargetField
	for _, key := range keys {
		node := schema.Properties[key]
		kui, _ := ui[key].(map[string]any)
		title, _ := kui["ui:title"].(string)
		if title == "" {
			title, _ = node["title"].(string)
		}
		if title == "" {
			title = key
		}
		f := TargetField{Kind: s.Kind, Key: key, Title: title}
		switch fieldKind(node) {
		case "choice":
			f.Options = optionsOfNode(node, kui)
		case "multi":
			f.Options = optionsOfNode(asMap(node["items"]), kui)
		case "boolean":
			f.Options = []TargetOption{{Value: "true", Label: "はい"}, {Value: "false", Label: "いいえ"}}
		default:
			continue
		}
		if len(f.Options) == 0 && fieldKind(node) != "boolean" {
			continue
		}
		out = append(out, f)
	}
	return out, nil
}

// orderedKeys は項目の並び。ui:order（ui_schema のルート）を先に、残りは名前順。
func orderedKeys(props map[string]map[string]any, ui map[string]any) []string {
	var order []string
	if raw, ok := ui["ui:order"].([]any); ok {
		for _, v := range raw {
			if s, ok := v.(string); ok {
				order = append(order, s)
			}
		}
	}
	seen := map[string]bool{}
	var keys []string
	for _, k := range order {
		if _, ok := props[k]; ok && !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	var rest []string
	for k := range props {
		if !seen[k] && k != "id" {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	return append(keys, rest...)
}

// fieldKind は項目の入力の種類（choice・multi・boolean）。対象に使えないものは空。
func fieldKind(node map[string]any) string {
	if node == nil || node["format"] == "file-ref" {
		return ""
	}
	typ, _ := node["type"].(string)
	switch typ {
	case "array":
		items := asMap(node["items"])
		if _, ok := items["enum"].([]any); ok {
			return "multi"
		}
		if _, ok := items["oneOf"].([]any); ok {
			return "multi"
		}
		return ""
	case "boolean":
		return "boolean"
	case "", "string", "number", "integer":
		if _, ok := node["enum"].([]any); ok {
			return "choice"
		}
		if _, ok := node["oneOf"].([]any); ok {
			return "choice"
		}
	}
	return ""
}

// optionsOfNode は選択肢（oneOf の const と title、または enum と ui:enumNames）。値は文字列にする。
func optionsOfNode(node map[string]any, ui map[string]any) []TargetOption {
	var names []any
	if n, ok := ui["ui:enumNames"].([]any); ok {
		names = n
	}
	var out []TargetOption
	if one, ok := node["oneOf"].([]any); ok {
		for _, o := range one {
			m := asMap(o)
			c, ok := m["const"]
			if !ok {
				continue
			}
			v := scalarString(c)
			label, _ := m["title"].(string)
			if label == "" {
				label = v
			}
			out = append(out, TargetOption{Value: v, Label: label})
		}
		return out
	}
	if enum, ok := node["enum"].([]any); ok {
		for i, e := range enum {
			v := scalarString(e)
			label := v
			if i < len(names) {
				if s, ok := names[i].(string); ok {
					label = s
				}
			}
			out = append(out, TargetOption{Value: v, Label: label})
		}
	}
	return out
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// scalarString は選択肢の値を文字列にする（フォームの String(v) と同じ。数は 10 進）。
func scalarString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	}
	b, _ := json.Marshal(v)
	return string(b)
}
