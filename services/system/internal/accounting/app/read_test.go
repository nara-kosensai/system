package app

import (
	"errors"
	"testing"
)

func TestValidateSuggestion(t *testing.T) {
	price := int64(1000)
	ok := ReadSuggestion{Payee: " 文房具店 ", PurchasedOn: "2026-10-03", AmountYen: 2000,
		Lines: []ReadLine{{Kind: "item", Name: "ノート", Quantity: "2", UnitPrice: &price, Amount: 2000}}}
	got, err := ValidateSuggestion(ok)
	if err != nil || got.Payee != "文房具店" {
		t.Fatalf("正しい結果が通らない: %v %+v", err, got)
	}
	bad := []ReadSuggestion{
		{AmountYen: -1},
		{PurchasedOn: "2026/10/03"},
		{Lines: []ReadLine{{Kind: "gift", Name: "x", Amount: 1}}},
		{Lines: []ReadLine{{Kind: "item", Name: "x", Amount: 1}}}, // 数量と単価がない
	}
	for i, s := range bad {
		if _, err := ValidateSuggestion(s); !errors.Is(err, ErrReadInvalid) {
			t.Fatalf("%d: 形が違うのに通った: %v", i, err)
		}
	}
	if !LinesMismatch(2100, []ReadLine{{Amount: 2000}}) || LinesMismatch(2000, []ReadLine{{Amount: 2000}}) || LinesMismatch(0, nil) {
		t.Fatal("合計と明細の和の判定が違う")
	}
}
