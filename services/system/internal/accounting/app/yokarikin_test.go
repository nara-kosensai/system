package app

import (
	"bytes"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/fumikun/hr/services/system/internal/accounting/templates"
)

func blankFile(t *testing.T) *excelize.File {
	t.Helper()
	f, err := excelize.OpenReader(bytes.NewReader(templates.YokarikinBlank))
	if err != nil {
		t.Fatalf("様式を開けない: %v", err)
	}
	return f
}

func cell(t *testing.T, f *excelize.File, sheet, c string) string {
	t.Helper()
	v, err := f.GetCellValue(sheet, c, excelize.Options{RawCellValue: true})
	if err != nil {
		t.Fatalf("%s!%s: %v", sheet, c, err)
	}
	return v
}

// 概算: 内訳と受け取った額。精算の欄と戻入・追給の○は空。現金払の○は残す
func TestFillCashFundEstimate(t *testing.T) {
	f := blankFile(t)
	defer f.Close()
	dept := CashFundDept{Received: 25000}
	in := CashFundFormInput{Mode: CashFundModeEstimate, Title: "企画の物品", Estimates: []FormItem{{Name: "木材", AmountYen: 20000}, {Name: "ペンキ", AmountYen: 5000}}}
	if err := fillCashFund(f, in, dept); err != nil {
		t.Fatalf("概算: %v", err)
	}
	sh := yokarikinSheetCashFund
	if cell(t, f, sh, "B15") != "木材" || cell(t, f, sh, "F16") != "5000" || cell(t, f, sh, "C10") != "企画の物品" {
		t.Fatalf("内訳か件名が入らない")
	}
	if cell(t, f, sh, "K26") != "○" {
		t.Fatalf("概算で現金払の○が消えた")
	}
	if cell(t, f, sh, "K32") != "" || cell(t, f, sh, "Q32") != "" {
		t.Fatalf("概算に戻入・追給の○が出ている")
	}
	if cell(t, f, sh, "P11") != "" || cell(t, f, sh, "P12") != "" {
		t.Fatalf("概算に精算の欄が残っている")
	}
}

// 概算の内訳の合計が受け取った額と合わないとき、出さない
func TestFillCashFundEstimateSumMismatch(t *testing.T) {
	f := blankFile(t)
	defer f.Close()
	in := CashFundFormInput{Mode: CashFundModeEstimate, Estimates: []FormItem{{Name: "木材", AmountYen: 1000}}}
	if err := fillCashFund(f, in, CashFundDept{Received: 25000}); err != ErrYokarikinInput {
		t.Fatalf("合計が合わないのに通った: %v", err)
	}
}

// 精算（戻入）: 概算額・精算額・戻入。戻入の○は K32、現金払の○は消す、内訳は空
func TestFillCashFundSettledReturn(t *testing.T) {
	f := blankFile(t)
	defer f.Close()
	dept := CashFundDept{Received: 25000, Used: 23000, ReturnedYen: 2000, Settled: true}
	if err := fillCashFund(f, CashFundFormInput{Mode: CashFundModeSettle, PayeeName: "担当 太郎"}, dept); err != nil {
		t.Fatalf("精算: %v", err)
	}
	sh := yokarikinSheetCashFund
	if cell(t, f, sh, "P10") != "25000" || cell(t, f, sh, "F22") != "23000" || cell(t, f, sh, "P12") != "2000" {
		t.Fatalf("概算額・精算額・戻入が違う: %s %s %s", cell(t, f, sh, "P10"), cell(t, f, sh, "F22"), cell(t, f, sh, "P12"))
	}
	if cell(t, f, sh, "K32") != "○" || cell(t, f, sh, "Q32") != "" {
		t.Fatalf("戻入の○が違う")
	}
	if cell(t, f, sh, "K26") != "" {
		t.Fatalf("精算で現金払の○が残っている")
	}
	if cell(t, f, sh, "B15") != "" {
		t.Fatalf("精算に内訳が残っている")
	}
	if cell(t, f, sh, "B27") != "担当 太郎" {
		t.Fatalf("支払先が入らない")
	}
}

// 精算（追給）: 戻入が負。追給の○は Q32
func TestFillCashFundSettledSupplement(t *testing.T) {
	f := blankFile(t)
	defer f.Close()
	dept := CashFundDept{Received: 25000, Used: 26000, ReturnedYen: -1000, Settled: true}
	if err := fillCashFund(f, CashFundFormInput{Mode: CashFundModeSettle}, dept); err != nil {
		t.Fatalf("追給: %v", err)
	}
	sh := yokarikinSheetCashFund
	if cell(t, f, sh, "P12") != "-1000" || cell(t, f, sh, "Q32") != "○" || cell(t, f, sh, "K32") != "" {
		t.Fatalf("追給の表示が違う: P12=%s Q32=%s K32=%s", cell(t, f, sh, "P12"), cell(t, f, sh, "Q32"), cell(t, f, sh, "K32"))
	}
}

// 精算の様式は精算ずみの部署だけ
func TestFillCashFundSettleNeedsSettled(t *testing.T) {
	f := blankFile(t)
	defer f.Close()
	if err := fillCashFund(f, CashFundFormInput{Mode: CashFundModeSettle}, CashFundDept{Received: 1000}); err != ErrCashFundNotSettled {
		t.Fatalf("未精算の部署で精算の様式が出た: %v", err)
	}
}

// 様式3: 業者振込は振込と当方、現金払は現金払いだけ（当方は消す）
func TestFillInvoiceMarks(t *testing.T) {
	in := InvoiceFormInput{Date: "2026-10-07", Title: "景品", BilledYen: 29800, FeeYen: 0, Payee: "業者", ByTransfer: true}
	f := blankFile(t)
	defer f.Close()
	if err := fillInvoice(f, in); err != nil {
		t.Fatalf("振込: %v", err)
	}
	sh := yokarikinSheetInvoice
	if cell(t, f, sh, "K18") != "○" || cell(t, f, sh, "N18") != "○" || cell(t, f, sh, "K31") != "" {
		t.Fatalf("業者振込の○が違う")
	}
	in.ByTransfer = false
	g := blankFile(t)
	defer g.Close()
	if err := fillInvoice(g, in); err != nil {
		t.Fatalf("現金払: %v", err)
	}
	if cell(t, g, sh, "K31") != "○" || cell(t, g, sh, "N18") != "" || cell(t, g, sh, "K18") != "" {
		t.Fatalf("現金払の○が違う")
	}
}

// 様式1: 定型文と件名の並び（記入例どおり）
func TestFillTransferText(t *testing.T) {
	f := blankFile(t)
	defer f.Close()
	if err := fillTransfer(f, TransferFormInput{Date: "2026-10-01", Count: 1, AmountYen: 50000}); err != nil {
		t.Fatalf("様式1: %v", err)
	}
	sh := yokarikinSheetTransfer
	if cell(t, f, sh, "B21") != yokarikinTransferPurpose {
		t.Fatalf("内容の定型文が違う")
	}
	if cell(t, f, sh, "C12") != "高専祭運営費振替（\u30001\u3000）回目" {
		t.Fatalf("件名の並びが違う: %q", cell(t, f, sh, "C12"))
	}
}

// 頼んだ様式のシートだけ残り、A4 横1枚に収まる設定になる
func TestKeepOnlySheet(t *testing.T) {
	f := blankFile(t)
	defer f.Close()
	if err := keepOnlySheet(f, yokarikinSheetInvoice); err != nil {
		t.Fatalf("残す: %v", err)
	}
	if got := f.GetSheetList(); len(got) != 1 || got[0] != yokarikinSheetInvoice {
		t.Fatalf("残ったシート: %v", got)
	}
}
