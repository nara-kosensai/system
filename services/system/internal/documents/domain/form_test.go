package domain

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestFormRules(t *testing.T) {
	if err := CheckSchema(json.RawMessage(`{"type":"object"}`)); err != nil {
		t.Fatalf("オブジェクトを通さない: %v", err)
	}
	for _, bad := range []string{`[]`, `"x"`, `null`, `{`} {
		if err := CheckSchema(json.RawMessage(bad)); !errors.Is(err, ErrSchemaInvalid) {
			t.Fatalf("%s を通した: %v", bad, err)
		}
	}
	if err := CheckEditable(false); err != nil {
		t.Fatalf("下書きを変えられない: %v", err)
	}
	if err := CheckEditable(true); !errors.Is(err, ErrPublished) {
		t.Fatalf("公開した版を変えられた: %v", err)
	}
}
