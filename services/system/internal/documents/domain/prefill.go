package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
)

// ErrPrefillPath は x-prefill のパスが、台帳の項目として知らないものだったとき（11-FR-03）。様式の保存で拒む。
var ErrPrefillPath = errors.New("documents: unknown x-prefill path")

// PrefillPaths は x-prefill で使える台帳のパスと、その意味（11-FR-03）。
// ここと docs/manual/admin/documents-forms.md の表は一致させる。足すときは両方を直す。
var PrefillPaths = map[string]string{
	"organization.name":          "団体名",
	"participation.name":         "企画名・店名（参加の名前）",
	"participation.location":     "場所",
	"participation.customerCode": "顧客コード",
	"representative.name":        "代表者の名前（参加の代表者の所属の人）",
	"members.names":              "構成員の名前（所属の全員。読点で区切る）",
}

// PrefillSpec は様式の項目の x-prefill（項目の名前 → 台帳のパス）を返す。トップレベルの項目だけを見る。
func PrefillSpec(schema json.RawMessage) (map[string]string, error) {
	var doc struct {
		Properties map[string]struct {
			Prefill *string `json:"x-prefill"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(schema, &doc); err != nil {
		return nil, ErrSchemaInvalid
	}
	out := map[string]string{}
	for key, p := range doc.Properties {
		if p.Prefill != nil {
			out[key] = *p.Prefill
		}
	}
	return out, nil
}

// CheckPrefill は様式の定義の x-prefill が、台帳の既知のパスだけを指すことを確かめる（11-FR-03）。
// 知らないパス（や文字列でない値）は、保存の段で拒む。どの項目がだめかを文に入れる。
func CheckPrefill(schema json.RawMessage) error {
	spec, err := PrefillSpec(schema)
	if err != nil {
		return err
	}
	keys := make([]string, 0, len(spec))
	for k := range spec {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if _, ok := PrefillPaths[spec[k]]; !ok {
			return fmt.Errorf("%w: %s (%s)", ErrPrefillPath, spec[k], k)
		}
	}
	return nil
}
