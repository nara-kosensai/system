package app

import (
	"encoding/json"
	"errors"
)

// ErrReviewerOnlyField は提出者が審査者だけが書ける項目（x-editableBy: reviewer）に書いたことを表す（11-FR-03）。
var ErrReviewerOnlyField = errors.New("submission: a reviewer-only field cannot be written by the submitter")

// ReviewerOnlyKeys は様式の JSON Schema で x-editableBy: reviewer の項目名を返す（11-FR-03）。
func ReviewerOnlyKeys(schema json.RawMessage) ([]string, error) {
	var doc struct {
		Properties map[string]struct {
			EditableBy string `json:"x-editableBy"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(schema, &doc); err != nil {
		return nil, err
	}
	var keys []string
	for k, p := range doc.Properties {
		if p.EditableBy == "reviewer" {
			keys = append(keys, k)
		}
	}
	return keys, nil
}

// checkSubmitterDraft は提出者の下書きに審査者だけの項目が入っていないか調べる。
func checkSubmitterDraft(schema, draft json.RawMessage) error {
	keys, err := ReviewerOnlyKeys(schema)
	if err != nil {
		return err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(draft, &m); err != nil {
		return err
	}
	for _, k := range keys {
		if _, ok := m[k]; ok {
			return ErrReviewerOnlyField
		}
	}
	return nil
}
