package app

import (
	"strings"
	"testing"
)

func TestYenStr(t *testing.T) {
	cases := map[int64]string{0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567", -2500: "-2,500"}
	for in, want := range cases {
		if got := yenStr(in); got != want {
			t.Fatalf("yenStr(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestStatementHasLinesSubtotalAndTotal(t *testing.T) {
	up := int64(1000)
	doc := SubmissionDoc{
		Row: SubmissionRow{Title: "7月", CreatedOn: "2026-12-30", AmountYen: 3000},
		Receipts: []Receipt{{
			ReceiptNo: 4, Payee: "△△商店", PurchasedOn: "2026-10-03", PayerName: "山田", Amount: 3000,
			Lines: []ReceiptLine{{Name: "ペン", Quantity: "3", UnitPrice: &up, Amount: 3000}},
		}},
	}
	html, err := renderStatement(doc)
	if err != nil {
		t.Fatal(err)
	}
	s := string(html)
	for _, want := range []string{"領収書番号 4", "購入先 △△商店", "ペン", "1,000", "小計", "合計 3,000 円"} {
		if !strings.Contains(s, want) {
			t.Fatalf("明細書に %q がない", want)
		}
	}
}

func TestPayeeTotalsGroupsByName(t *testing.T) {
	doc := SubmissionDoc{Receipts: []Receipt{
		{PayerName: "山田", Amount: 100}, {PayerName: "佐藤", Amount: 50}, {PayerName: "山田", Amount: 200},
	}}
	got := doc.PayeeTotals()
	if len(got) != 2 || got[0].PayerName != "佐藤" || got[1].PayerName != "山田" || got[1].Count != 2 || got[1].AmountYen != 300 {
		t.Fatalf("立替者ごとの合計が合わない: %+v", got)
	}
}

func TestPasteSheetNamesReceiptAndAmount(t *testing.T) {
	h, err := renderPasteSheet(Receipt{ReceiptNo: 7, Payee: "〇〇商店", Amount: 12800})
	if err != nil {
		t.Fatal(err)
	}
	s := string(h)
	for _, want := range []string{"領収書番号 7", "〇〇商店", "12,800", "紙の原本を、ここに貼ってください"} {
		if !strings.Contains(s, want) {
			t.Fatalf("原本を貼る紙に %q がない", want)
		}
	}
}
