package app

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

// 足りない項目は、項目ごとに一件（pointer は項目そのもの）。外れた型は keyword を持つ（11-FR-21）。
func TestValidateDraftFieldErrors(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","required":["name","members"],"properties":{
"name":{"type":"string"},
"members":{"type":"array","items":{"type":"object","required":["name"],"properties":{"name":{"type":"string"}}}}}}`)

	err := validateDraft(schema, json.RawMessage(`{"members":[{}]}`))
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("ValidationError を期待: %v", err)
	}
	got := []string{}
	for _, f := range ve.Fields {
		got = append(got, f.Pointer+"|"+f.Keyword)
	}
	slices.Sort(got)
	if want := []string{"/members/0/name|required", "/name|required"}; !slices.Equal(got, want) {
		t.Fatalf("fields: got %v want %v", got, want)
	}

	err = validateDraft(schema, json.RawMessage(`{"name":1,"members":[]}`))
	if !errors.As(err, &ve) || len(ve.Fields) != 1 || ve.Fields[0].Pointer != "/name" || ve.Fields[0].Keyword != "type" {
		t.Fatalf("型の違い: %+v %v", ve, err)
	}

	if err := validateDraft(schema, json.RawMessage(`{"name":"山田","members":[{"name":"佐藤"}]}`)); err != nil {
		t.Fatalf("合う下書きは通る: %v", err)
	}
}
