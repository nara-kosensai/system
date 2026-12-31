package domain

import (
	"encoding/json"
	"testing"
)

func TestDiffFieldsAndRowsByID(t *testing.T) {
	from := json.RawMessage(`{"name":"模擬店","count":1,"rows":[{"id":"a","qty":2},{"id":"b","qty":3}]}`)
	to := json.RawMessage(`{"name":"模擬店２","rows":[{"id":"b","qty":5},{"id":"c","qty":1}]}`)
	got, err := Diff(from, to)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"/name":       ChangeChanged,
		"/count":      ChangeRemoved,
		"/rows/a":     ChangeRemoved,
		"/rows/b/qty": ChangeChanged,
		"/rows/c":     ChangeAdded,
	}
	if len(got) != len(want) {
		t.Fatalf("差分の数: %+v", got)
	}
	for _, c := range got {
		if want[c.Pointer] != c.Kind {
			t.Fatalf("差分が違う: %+v", c)
		}
	}
}

func TestDiffEscapesPointer(t *testing.T) {
	got, err := Diff(json.RawMessage(`{"a/b":1}`), json.RawMessage(`{"a/b":2}`))
	if err != nil || len(got) != 1 || got[0].Pointer != "/a~1b" {
		t.Fatalf("JSON Pointer の エスケープ: %+v %v", got, err)
	}
}
