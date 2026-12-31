package app

import (
	"strings"
	"testing"

	"golang.org/x/text/encoding/japanese"
)

func TestDecodeImportCSV(t *testing.T) {
	const want = "参加,種類,氏名,メール,役割\n"
	// UTF-8 の BOM 付き
	if got, err := DecodeImportCSV([]byte("\ufeff" + want)); err != nil || got != want {
		t.Fatalf("BOM 付き UTF-8: %q %v", got, err)
	}
	// BOM なしの UTF-8
	if got, err := DecodeImportCSV([]byte(want)); err != nil || got != want {
		t.Fatalf("UTF-8: %q %v", got, err)
	}
	// Shift_JIS
	sjis, err := japanese.ShiftJIS.NewEncoder().Bytes([]byte(want))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := DecodeImportCSV(sjis); err != nil || got != want {
		t.Fatalf("Shift_JIS: %q %v", got, err)
	}
}

func TestParseImportCSVRowLimitAndHeader(t *testing.T) {
	rows, err := ParseImportCSV("参加,種類,氏名,メール,役割\n店A,shop,山田,y@example.test,member\n")
	if err != nil || len(rows) != 1 || rows[0].Name != "山田" || rows[0].Role != "member" {
		t.Fatalf("行: %+v %v", rows, err)
	}
	if _, err := ParseImportCSV("名前,メール\n"); err == nil {
		t.Fatal("見出しの違いを通した")
	}
	var b strings.Builder
	b.WriteString("参加,種類,氏名,メール,役割\n")
	for i := 0; i <= ImportRowLimit; i++ {
		b.WriteString("店A,shop,名,m@example.test,member\n")
	}
	if _, err := ParseImportCSV(b.String()); err != ErrImportTooLarge {
		t.Fatalf("1万行を超えた: %v", err)
	}
}
