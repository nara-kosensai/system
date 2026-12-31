package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/services/system/internal/accounting/templates"
)

// ErrCashFundUnknownDept は、その年度に後援会の現金がない部署のとき。
var ErrCashFundUnknownDept = errors.New("cash fund department not found")

// ErrCashFundNotSettled は、精算ずみでない部署の精算の様式を出そうとしたとき。
var ErrCashFundNotSettled = errors.New("cash fund is not settled yet")

// ErrYokarikinInput は様式に入れる値が足りない・おかしいとき。
var ErrYokarikinInput = errors.New("yokarikin form input is invalid")

// 預り金の様式の sheet 名と欄（記入例の位置に合わせた。空の様式の行）。
const (
	yokarikinSheetTransfer = "振替依頼書（様式1）"
	yokarikinSheetCashFund = "支出依頼書（様式2）"
	yokarikinSheetInvoice  = "支出依頼書請求書払（様式3）"
)

const (
	yokarikinTransferPurpose = "高専祭を準備するに当たり当面使用する現金の引出しを依頼するもの。"
	yokarikinMaxItems        = 5
)

// 払い方の mode（様式2）
const (
	CashFundModeEstimate = "estimate" // 概算（お金を受け取る前）
	CashFundModeSettle   = "settle"   // 精算（使ったあと）
)

// CashFundFormInput は様式2に入れる値。
type CashFundFormInput struct {
	Mode      string // estimate か settle
	Date      string // 2006-01-02。空なら日付は空のまま
	Title     string // 件名（C10）
	PayeeName string // 支払先（B27）。担当の学生の氏名。空なら空のまま
	Estimates []FormItem
}

// FormItem は概算の内訳の1行（最大5行）。
type FormItem struct {
	Name      string
	AmountYen int64
}

// TransferFormInput は様式1（振替依頼書）に入れる値。
type TransferFormInput struct {
	Date      string // 2006-01-02
	Count     int    // 件名の「○回目」
	AmountYen int64  // 振替額（B15）
}

// InvoiceFormInput は様式3（請求書払い）に入れる値。
type InvoiceFormInput struct {
	Date       string // 2006-01-02
	Title      string // 件名（C12）
	BilledYen  int64  // 請求額（C16）
	FeeYen     int64  // 振込手数料（C17）。支出額 C20 は式で出る
	Payee      string // 支払先（L15）
	ByTransfer bool   // true: 業者への振込、false: 立て替えた学生への現金払
}

// CashFundForm は部署の様式2（支出依頼書）を Excel で返す。会計の担当・管理者だけ。
// 概算は内訳と受け取った額、精算は使った額と戻入・追給を書く。口座番号は入れない（現金払い）。
func (s *Service) CashFundForm(ctx context.Context, a Actor, fy uuid.UUID, deptID string, in CashFundFormInput) ([]byte, string, error) {
	funds, err := s.CashFunds(ctx, a, fy)
	if err != nil {
		return nil, "", err
	}
	var dept *CashFundDept
	for i := range funds {
		if funds[i].DeptID == deptID {
			dept = &funds[i]
			break
		}
	}
	if dept == nil {
		return nil, "", ErrCashFundUnknownDept
	}
	if in.Mode == "" { // 指定がなければ、精算ずみなら精算、そうでなければ概算
		in.Mode = CashFundModeEstimate
		if dept.Settled {
			in.Mode = CashFundModeSettle
		}
	}
	f, err := openYokarikin()
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	if err := fillCashFund(f, in, *dept); err != nil {
		return nil, "", err
	}
	if err := keepOnlySheet(f, yokarikinSheetCashFund); err != nil {
		return nil, "", err
	}
	out, name, err := writeForm(f, "yokarikin-cashfund-"+deptID+".xlsx")
	if err != nil {
		return nil, "", err
	}
	if s.Audit != nil {
		if err := s.Audit.Record(ctx, auditport.Event{
			ActorPersonID: a.PersonID,
			Action:        "accounting.cash-fund.form.export",
			ResourceKind:  "accounting_cash_fund",
			ResourceID:    deptID,
			Result:        "success",
			Changes:       map[string]any{"fiscalYearId": fy.String(), "mode": in.Mode},
		}); err != nil {
			return nil, "", err
		}
	}
	return out, name, nil
}

// fillCashFund は様式2の欄を埋める（DB に依らない。試験でも使う）。
//
// 概算: 内訳（B15:F19）と受け取った額の合計を入れ、精算額・戻入/追給と、その○は空。現金払の○（K26）は残す。
// 精算: 概算額（P10）に受け取った額、精算額（F22）に使った額、戻入・追給額（P12）に戻す額（負なら追給）。
//
//	内訳は空。現金払の○（K26）は消し、戻入（K32）か追給（Q32）に○を付ける。
func fillCashFund(f *excelize.File, in CashFundFormInput, dept CashFundDept) error {
	sh := yokarikinSheetCashFund
	if err := setOptionalText(f, sh, "B27", in.PayeeName); err != nil {
		return err
	}
	if in.Date != "" {
		d, err := reiwaDate(in.Date)
		if err != nil {
			return err
		}
		if err := f.SetCellValue(sh, "S6", d); err != nil {
			return err
		}
	}
	if in.Title != "" {
		if err := f.SetCellValue(sh, "C10", in.Title); err != nil {
			return err
		}
	}
	switch in.Mode {
	case CashFundModeEstimate, "":
		if err := fillEstimates(f, in.Estimates, dept.Received); err != nil {
			return err
		}
		// 精算の欄は空（式の P11・P12 も空にする）
		for _, c := range []string{"P11", "P12"} {
			if err := f.SetCellValue(sh, c, ""); err != nil {
				return err
			}
		}
	case CashFundModeSettle:
		if !dept.Settled {
			return ErrCashFundNotSettled
		}
		if len(in.Estimates) > 0 {
			return ErrYokarikinInput // 精算の様式は内訳を書かない
		}
		if err := f.SetCellValue(sh, "P10", dept.Received); err != nil {
			return err
		}
		if err := f.SetCellValue(sh, "F22", dept.Used); err != nil {
			return err
		}
		if err := f.SetCellValue(sh, "P12", dept.ReturnedYen); err != nil {
			return err
		}
		// 精算では現金払の○を消し、戻入（K32）か追給（Q32）に○
		if err := f.SetCellValue(sh, "K26", ""); err != nil {
			return err
		}
		mark := "K32"
		if dept.ReturnedYen < 0 {
			mark = "Q32"
		}
		if err := f.SetCellValue(sh, mark, "○"); err != nil {
			return err
		}
	default:
		return ErrYokarikinInput
	}
	return nil
}

// fillEstimates は概算の内訳を入れる。内訳がなければ受け取った額を1行で入れる。合計は受け取った額と合うこと。
func fillEstimates(f *excelize.File, items []FormItem, received int64) error {
	sh := yokarikinSheetCashFund
	if len(items) == 0 {
		return f.SetCellValue(sh, "F15", received)
	}
	if len(items) > yokarikinMaxItems {
		return ErrYokarikinInput
	}
	var sum int64
	for i, it := range items {
		if it.Name == "" || it.AmountYen <= 0 {
			return ErrYokarikinInput
		}
		sum += it.AmountYen
		row := 15 + i
		if err := f.SetCellValue(sh, fmt.Sprintf("B%d", row), it.Name); err != nil {
			return err
		}
		if err := f.SetCellValue(sh, fmt.Sprintf("F%d", row), it.AmountYen); err != nil {
			return err
		}
	}
	if sum != received {
		return ErrYokarikinInput
	}
	return nil
}

// TransferForm は様式1（振替依頼書）を、入れた値で埋めて返す。会計の担当・管理者だけ。
// 振替元口座は番号をコードに書かず、空のままにする。
func (s *Service) TransferForm(ctx context.Context, a Actor, fy uuid.UUID, in TransferFormInput) ([]byte, string, error) {
	if err := s.manage(ctx, a, fy); err != nil {
		return nil, "", err
	}
	if err := fillTransfer(nil, in); err != nil {
		return nil, "", err
	}
	f, err := openYokarikin()
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	if err := fillTransfer(f, in); err != nil {
		return nil, "", err
	}
	if err := keepOnlySheet(f, yokarikinSheetTransfer); err != nil {
		return nil, "", err
	}
	return writeForm(f, "yokarikin-transfer.xlsx")
}

func fillTransfer(f *excelize.File, in TransferFormInput) error {
	date, err := reiwaDate(in.Date)
	if err != nil {
		return err
	}
	if in.Count < 1 || in.Count > 99 || in.AmountYen <= 0 {
		return ErrYokarikinInput
	}
	if f == nil {
		return nil // 入力の確認だけ
	}
	sh := yokarikinSheetTransfer
	sets := []struct {
		cell  string
		value any
	}{
		{"S7", date},
		{"C12", fmt.Sprintf("高専祭運営費振替（\u3000%d\u3000）回目", in.Count)},
		{"B15", in.AmountYen},
		{"B21", yokarikinTransferPurpose},
	}
	for _, c := range sets {
		if err := f.SetCellValue(sh, c.cell, c.value); err != nil {
			return err
		}
	}
	return nil
}

// InvoiceForm は様式3（請求書払い）を、入れた値で埋めて返す。会計の担当・管理者だけ。
// 支払先の口座番号は入れない（振込先の欄は空のまま）。
func (s *Service) InvoiceForm(ctx context.Context, a Actor, fy uuid.UUID, in InvoiceFormInput) ([]byte, string, error) {
	if err := s.manage(ctx, a, fy); err != nil {
		return nil, "", err
	}
	f, err := openYokarikin()
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	if err := fillInvoice(f, in); err != nil {
		return nil, "", err
	}
	if err := keepOnlySheet(f, yokarikinSheetInvoice); err != nil {
		return nil, "", err
	}
	return writeForm(f, "yokarikin-invoice.xlsx")
}

func fillInvoice(f *excelize.File, in InvoiceFormInput) error {
	date, err := reiwaDate(in.Date)
	if err != nil {
		return err
	}
	if in.Title == "" || in.BilledYen <= 0 || in.FeeYen < 0 || in.Payee == "" {
		return ErrYokarikinInput
	}
	sh := yokarikinSheetInvoice
	sets := []struct {
		cell  string
		value any
	}{
		{"S7", date},
		{"C12", in.Title},
		{"C16", in.BilledYen},
		{"C17", in.FeeYen},
		{"L15", in.Payee},
	}
	for _, c := range sets {
		if err := f.SetCellValue(sh, c.cell, c.value); err != nil {
			return err
		}
	}
	// 払い方の○（記入例の欄）。業者振込は振込（K18）と、振込手数料の当方（N18）。現金払は現金払い（K31）だけ。
	if in.ByTransfer {
		if err := f.SetCellValue(sh, "K18", "○"); err != nil {
			return err
		}
		if err := f.SetCellValue(sh, "N18", "○"); err != nil {
			return err
		}
		if err := f.SetCellValue(sh, "K31", ""); err != nil {
			return err
		}
	} else {
		if err := f.SetCellValue(sh, "K31", "○"); err != nil {
			return err
		}
		if err := f.SetCellValue(sh, "N18", ""); err != nil {
			return err
		}
	}
	return nil
}

// YokarikinBlank は預り金の様式（空の Excel、様式1〜3）。欄の対応が決まるまで、記入しないものを配る。会計の担当・管理者だけ。
func (s *Service) YokarikinBlank(ctx context.Context, a Actor, fy uuid.UUID) ([]byte, string, error) {
	if err := s.manage(ctx, a, fy); err != nil {
		return nil, "", err
	}
	return templates.YokarikinBlank, "yokarikin-youshiki-blank.xlsx", nil
}

// openYokarikin は埋め込みの様式（3シート）を開く。
func openYokarikin() (*excelize.File, error) {
	return excelize.OpenReader(bytes.NewReader(templates.YokarikinBlank))
}

// keepOnlySheet は、頼まれた様式のシートだけ残す。印刷は A4 横1枚。
func keepOnlySheet(f *excelize.File, keep string) error {
	for _, name := range f.GetSheetList() {
		if name == keep {
			continue
		}
		if err := f.DeleteSheet(name); err != nil {
			return err
		}
	}
	if err := f.SetPageLayout(keep, &excelize.PageLayoutOptions{
		Size:        intPtr(9), // A4
		Orientation: strPtr("landscape"),
		FitToWidth:  intPtr(1),
		FitToHeight: intPtr(1),
	}); err != nil {
		return err
	}
	return f.SetSheetProps(keep, &excelize.SheetPropsOptions{FitToPage: boolPtr(true)})
}

func setOptionalText(f *excelize.File, sheet, cell, v string) error {
	if v == "" {
		return nil
	}
	return f.SetCellValue(sheet, cell, v)
}

// reiwaDate は 2026-01-05 を「令和8年1月5日」の形にする（令和元年は2019年）。
func reiwaDate(s string) (string, error) {
	t, err := time.Parse("2006-01-02", s)
	if err != nil || t.Year() < 2019 {
		return "", ErrYokarikinInput
	}
	return fmt.Sprintf("令和%d年%d月%d日", t.Year()-2018, int(t.Month()), t.Day()), nil
}

func writeForm(f *excelize.File, name string) ([]byte, string, error) {
	if err := f.SetCalcProps(&excelize.CalcPropsOptions{FullCalcOnLoad: boolPtr(true)}); err != nil {
		return nil, "", err
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), name, nil
}

func boolPtr(b bool) *bool    { return &b }
func intPtr(i int) *int       { return &i }
func strPtr(s string) *string { return &s }
