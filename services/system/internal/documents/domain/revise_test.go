package domain

import (
	"encoding/json"
	"errors"
	"testing"
)

func raw(s string) json.RawMessage { return json.RawMessage(s) }

const reviseOld = `{"type":"object","properties":{
"name":{"type":"string","title":"名前"},
"color":{"type":"string","enum":["赤","青"]},
"tags":{"type":"array","items":{"type":"string","enum":["a","b","c"]}},
"rows":{"type":"array","items":{"type":"object","required":["c0"],"properties":{"id":{"type":"string"},"c0":{"type":"string"},"c1":{"type":"string"}}}}},
"allOf":[{"if":{"properties":{"color":{"const":"赤"}}},"then":{"properties":{"why":{"type":"string","title":"理由"}}}}]}`

func TestConformDraftRemovesOnlyWhatDisappeared(t *testing.T) {
	next := `{"type":"object","properties":{
"name":{"type":"string","maxLength":1},
"color":{"type":"string","enum":["青"]},
"tags":{"type":"array","items":{"type":"string","enum":["a","c"]}},
"rows":{"type":"array","items":{"type":"object","properties":{"id":{"type":"string"},"c1":{"type":"string"},"c9":{"type":"string"}}}}}}`
	got, changed, err := ConformDraft(raw(reviseOld), raw(next),
		raw(`{"name":"長い名前","color":"赤","tags":["a","b"],"rows":[{"id":"1","c0":"x","c1":"y"},{"id":"2"}],"why":"z","unknown":12345678901234567890}`))
	want := `{"name":"長い名前","tags":["a"],"rows":[{"id":"1","c1":"y"},{"id":"2"}],"unknown":12345678901234567890}`
	if err != nil || !changed || !SameJSON(got, raw(want)) {
		t.Fatalf("got %s changed=%v err=%v", got, changed, err)
	}
	if _, changed, _ := ConformDraft(raw(reviseOld), raw(reviseOld), raw(`{"color":"","rows":[{}],"tags":["b"]}`)); changed {
		t.Fatal("同じ様式なのに下書きを変えた")
	}
}

func TestConformDraftDropsItemsThatBecameReviewerOnly(t *testing.T) {
	got, _, err := ConformDraft(raw(`{"properties":{"a":{"type":"string"}}}`),
		raw(`{"properties":{"a":{"type":"string","x-editableBy":"reviewer"}}}`), raw(`{"a":"x"}`))
	if err != nil || string(got) != `{}` {
		t.Fatalf("got %s %v", got, err)
	}
}

func TestCheckItemChanges(t *testing.T) {
	past := []json.RawMessage{raw(`{"properties":{"gone":{"type":"string"},"rows":{"type":"array","items":{"type":"object","properties":{"c7":{"type":"string"}}}}}}`)}
	rows := func(col string) string {
		return `{"properties":{"rows":{"type":"array","items":{"type":"object","properties":{` + col + `}}}}}`
	}
	for name, tc := range map[string]struct {
		next string
		ok   bool
	}{
		"見出しと選択肢の変更":  {`{"properties":{"name":{"type":"string","title":"別"},"color":{"type":"string","enum":["緑"]}}}`, true},
		"新しい項目":       {`{"properties":{"fresh":{"type":"number"}}}`, true},
		"型の変更":        {`{"properties":{"name":{"type":"number"}}}`, false},
		"形式の変更":       {`{"properties":{"name":{"type":"string","format":"date"}}}`, false},
		"昔の名前の再利用":    {`{"properties":{"gone":{"type":"string"}}}`, false},
		"列の追加":        {rows(`"c0":{"type":"string"},"c8":{"type":"string"}`), true},
		"列の型の変更":      {rows(`"c0":{"type":"number"}`), false},
		"昔の列の名前の再利用":  {rows(`"c7":{"type":"string"}`), false},
		"条件つきの項目の型変更": {`{"then":{"properties":{"why":{"type":"number"}}}}`, false},
	} {
		err := CheckItemChanges(raw(reviseOld), raw(tc.next), past)
		if (err == nil) != tc.ok || (err != nil && !errors.Is(err, ErrItemIncompatible)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestItemDiffHidesOtherAndFollowsOrder(t *testing.T) {
	added, removed, err := ItemDiff(raw(`{"properties":{"a":{"title":"A"},"x":{"title":"X"}}}`), raw(`{}`),
		raw(`{"properties":{"x":{},"z":{"title":"Z"},"b":{"title":"B"},"z__other":{}}}`), raw(`{"ui:order":["z","b"]}`))
	if err != nil || len(added) != 2 || added[0].Key != "z" || added[1].Title != "B" || len(removed) != 1 || removed[0].Title != "A" {
		t.Fatalf("%v %v %v", added, removed, err)
	}
}

func TestCheckRevisableTargetKinds(t *testing.T) {
	for _, tc := range []struct {
		old, next []string
		ok        bool
	}{
		{[]string{"shop"}, []string{"shop", "stage"}, true}, {[]string{"shop"}, nil, true}, {nil, nil, true},
		{nil, []string{"shop"}, false}, {[]string{"shop", "stage"}, []string{"shop"}, false},
	} {
		if err := CheckRevisable(tc.old, tc.next); (err == nil) != tc.ok {
			t.Errorf("%v → %v: %v", tc.old, tc.next, err)
		}
	}
}
