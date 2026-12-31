// Package domain は書類の様式の規則（SPEC-11）。ID などの持ち物は app が持つ。
package domain

import (
	"encoding/json"
	"errors"
	"slices"
)

// templateKey は、雛形のファイルを指す項目の名前（file 型の項目の templateFileId）
const templateKey = "templateFileId"

var (
	// ErrPublished は、公開した版を変えようとしたとき（11-FR-04）。変更は新しい版で行う。
	ErrPublished = errors.New("documents: a published version cannot be changed")
	// ErrSchemaInvalid は、様式の定義が JSON のオブジェクトでないとき（11-FR-02）。
	ErrSchemaInvalid = errors.New("documents: form definition must be a JSON object")
	// ErrUISchemaInvalid は、画面の定義（UI Schema）が JSON のオブジェクトでないとき（11-FR-02）。
	ErrUISchemaInvalid = errors.New("documents: UI definition must be a JSON object")
	// ErrNotFound は、様式・版がないとき。
	ErrNotFound = errors.New("documents: not found")
	// ErrNameRequired は、様式の名前がないとき。
	ErrNameRequired = errors.New("documents: form name is required")
	// ErrTemplateFile は、様式の雛形のファイル（templateFileId）が、ないか、検査を通っていないか、自分のものでないとき（11-FR-06）。
	ErrTemplateFile = errors.New("documents: template file is unknown, not clean, or not yours")
	// ErrDraftExists は、まだ公開していない版があるのに新しい版を作ろうとしたとき。先に公開する。
	ErrDraftExists = errors.New("documents: there is an unpublished version; publish it first")
	// ErrFormKind は様式の型が form・file・custom のどれでもないとき（11-FR-01）。
	ErrFormKind = errors.New("documents: form kind must be form, file or custom")
)

// FormKinds は様式の型（11-FR-01）。form は入力フォーム型（既定）、file は雛形のファイルを添付する型、custom は専用画面の型（JSON を持つ）。
var FormKinds = []string{"form", "file", "custom"}

// CheckFormKind は様式の型を確かめる。空なら既定の form。
func CheckFormKind(kind string) (string, error) {
	if kind == "" {
		return "form", nil
	}
	if !slices.Contains(FormKinds, kind) {
		return "", ErrFormKind
	}
	return kind, nil
}

// CheckSchema は様式の定義が JSON のオブジェクトであることを確かめる。
// JSON Schema 2020-12 としての検査は、項目の定義を作る段で入れる。
func CheckSchema(raw json.RawMessage) error {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return ErrSchemaInvalid
	}
	return nil
}

// CheckUISchema は UI Schema が JSON のオブジェクトであることを確かめる（11-FR-02）。
func CheckUISchema(raw json.RawMessage) error {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return ErrUISchemaInvalid
	}
	return nil
}

// CheckEditable は、版の定義を変えられるかを返す（公開していない版だけ変えられる）。
func CheckEditable(published bool) error {
	if published {
		return ErrPublished
	}
	return nil
}

// TemplateFileRefs は様式の定義に書かれた雛形のファイルの ID（文字列のまま）を返す（11-FR-06）。
// どの深さの項目でも、templateFileId の値を集める。値が文字列でなければ ErrTemplateFile。
func TemplateFileRefs(schema json.RawMessage) ([]string, error) {
	var doc any
	if err := json.Unmarshal(schema, &doc); err != nil {
		return nil, ErrSchemaInvalid
	}
	var out []string
	var walk func(v any) error
	walk = func(v any) error {
		switch x := v.(type) {
		case map[string]any:
			for k, child := range x {
				if k == templateKey {
					id, ok := child.(string)
					if !ok {
						return ErrTemplateFile
					}
					out = append(out, id)
					continue
				}
				if err := walk(child); err != nil {
					return err
				}
			}
		case []any:
			for _, child := range x {
				if err := walk(child); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(doc); err != nil {
		return nil, err
	}
	return out, nil
}
