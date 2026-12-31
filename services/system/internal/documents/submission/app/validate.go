package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
)

// validateDraft は下書きを様式の定義（JSON Schema 2020-12）で検査する（11-FR-21）。
// 合わない項目は、項目（JSON Pointer）ごとの ValidationError で返す。
func validateDraft(schema, draft json.RawMessage) error {
	var doc any
	if err := json.Unmarshal(schema, &doc); err != nil {
		return fmt.Errorf("submission: the form schema is not valid JSON: %w", err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("form.json", doc); err != nil {
		return fmt.Errorf("submission: the form schema cannot be added: %w", err)
	}
	sch, err := c.Compile("form.json")
	if err != nil {
		return fmt.Errorf("submission: the form schema cannot be compiled: %w", err)
	}
	var inst any
	if err := json.Unmarshal(draft, &inst); err != nil {
		return ErrDraftInvalid
	}
	err = sch.Validate(inst)
	if err == nil {
		return nil
	}
	var ve *jsonschema.ValidationError
	if !errors.As(err, &ve) {
		return err
	}
	ferr := &ValidationError{}
	collectFieldErrors(ve, &ferr.Fields)
	return ferr
}

// collectFieldErrors は入れ子のエラーの葉を、項目ごとのエラーに集める。
func collectFieldErrors(ve *jsonschema.ValidationError, out *[]FieldError) {
	if len(ve.Causes) == 0 {
		kw := ve.ErrorKind.KeywordPath()
		keyword := ""
		if len(kw) > 0 {
			keyword = kw[len(kw)-1]
		}
		// required の不足は、足りない項目ごとに一件。場所は足りない項目そのもの（例 /members/0/name）
		if req, ok := ve.ErrorKind.(*kind.Required); ok {
			for _, name := range req.Missing {
				tokens := append(slices.Clone(ve.InstanceLocation), name)
				*out = append(*out, FieldError{
					Pointer: jsonPointer(tokens),
					Message: "is required",
					Keyword: "required",
				})
			}
			return
		}
		*out = append(*out, FieldError{
			Pointer: jsonPointer(ve.InstanceLocation),
			Message: "does not satisfy " + strings.Join(kw, "/"),
			Keyword: keyword,
		})
		return
	}
	for _, c := range ve.Causes {
		collectFieldErrors(c, out)
	}
}

// jsonPointer は項目の場所（トークンの列）を JSON Pointer（RFC 6901）にする。
func jsonPointer(tokens []string) string {
	var sb strings.Builder
	for _, t := range tokens {
		sb.WriteByte('/')
		sb.WriteString(strings.NewReplacer("~", "~0", "/", "~1").Replace(t))
	}
	return sb.String()
}
