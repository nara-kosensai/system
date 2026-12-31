package app

import (
	"encoding/json"
	"testing"
)

// 販売届の様式の項目から、品目の配列と、商品名・価格のキーを取り出す（21-FR-76）
func TestNoticeListsFindsItemArraysAndKeys(t *testing.T) {
	schema := json.RawMessage(`{
	  "type": "object",
	  "properties": {
	    "shopName": {"type": "string", "title": "店名"},
	    "form": {
	      "type": "object",
	      "properties": {
	        "items": {
	          "type": "array", "title": "品目",
	          "items": {
	            "type": "object",
	            "properties": {
	              "name": {"type": "string", "title": "商品名"},
	              "price": {"type": "integer", "title": "価格"},
	              "note": {"type": "boolean"}
	            }
	          }
	        }
	      }
	    },
	    "tags": {"type": "array", "items": {"type": "string"}}
	  }
	}`)
	lists := NoticeLists(schema)
	if len(lists) != 1 {
		t.Fatalf("want 1 list, got %d: %+v", len(lists), lists)
	}
	l := lists[0]
	if l.Path != "form.items" || l.Label != "品目" {
		t.Fatalf("path/label: %+v", l)
	}
	if len(l.Keys) != 2 {
		t.Fatalf("want 2 keys (真偽値は出さない), got %+v", l.Keys)
	}
	if l.Keys[0] != (NoticeKey{Key: "name", Label: "商品名", Kind: "text"}) {
		t.Fatalf("name key: %+v", l.Keys[0])
	}
	if l.Keys[1] != (NoticeKey{Key: "price", Label: "価格", Kind: "number"}) {
		t.Fatalf("price key: %+v", l.Keys[1])
	}
}

func TestNoticeListsIgnoresBadSchema(t *testing.T) {
	if got := NoticeLists(json.RawMessage(`not json`)); len(got) != 0 {
		t.Fatalf("want none, got %+v", got)
	}
}
