package app

import (
	"bytes"
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	accountingapp "github.com/fumikun/hr/services/system/internal/accounting/app"
	accountingdomain "github.com/fumikun/hr/services/system/internal/accounting/domain"
	"github.com/fumikun/hr/services/system/internal/api"
)

// receiptItem は領収書1件を API の形にする。withLines のときだけ明細を入れる。
func receiptItem(r accountingapp.Receipt, withLines bool) api.AccountingReceiptItem {
	item := api.AccountingReceiptItem{
		Id:            r.ID,
		Source:        string(r.Source),
		DeptId:        uuid.MustParse(r.DeptID),
		DeptName:      r.DeptName,
		PayerPersonId: r.PayerID,
		PayerName:     r.PayerName,
		Payee:         r.Payee,
		PaymentKind:   api.AccountingReceiptItemPaymentKind(r.PaymentKind),
		AmountYen:     r.Amount,
		OriginalKind:  api.AccountingReceiptItemOriginalKind(r.OriginalKind),
		PaperReceived: r.PaperReceived,
		Status:        api.AccountingReceiptItemStatus(r.Status),
		FileId:        r.FileID,
	}
	if r.ReturnReason != "" {
		rr := r.ReturnReason
		item.ReturnReason = &rr
	}
	addressee := r.Addressee
	item.Addressee = &addressee
	kind := api.AccountingReceiptItemDocumentKind(r.DocumentKind)
	item.DocumentKind = &kind
	if len(r.DuplicateOf) > 0 {
		item.DuplicateOf = &r.DuplicateOf
	}
	if r.SubmittedOn != "" {
		by, on := r.SubmittedByName, r.SubmittedOn
		item.SubmittedByName = &by
		item.SubmittedOn = &on
	}
	if r.PurchasedOn != "" {
		d := r.PurchasedOn
		item.PurchasedOn = &d
	}
	if r.ReceiptNo > 0 {
		n := r.ReceiptNo
		item.ReceiptNo = &n
	}
	if withLines {
		lines := make([]api.AccountingReceiptLine, 0, len(r.Lines))
		for _, l := range r.Lines {
			al := api.AccountingReceiptLine{
				Seq:       l.Seq,
				Kind:      api.AccountingReceiptLineKind(l.Kind),
				Name:      l.Name,
				AmountYen: l.Amount,
			}
			if l.Quantity != "" {
				q := l.Quantity
				al.Quantity = &q
			}
			al.UnitPriceYen = l.UnitPrice
			if l.DeptID != "" {
				d := uuid.MustParse(l.DeptID)
				al.DeptId = &d
			}
			lines = append(lines, al)
		}
		item.Lines = &lines
	}
	return item
}

// ListAccountingReceipts は年度の領収書の一覧（見える範囲だけ）。
func (h *AccountingHandler) ListAccountingReceipts(ctx context.Context, req api.ListAccountingReceiptsRequestObject) (api.ListAccountingReceiptsResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.Svc.Receipts(ctx, a, req.Params.FiscalYearId)
	if err != nil {
		return nil, err
	}
	out := api.ListAccountingReceipts200JSONResponse{Items: []api.AccountingReceiptItem{}}
	for _, r := range rows {
		out.Items = append(out.Items, receiptItem(r, false))
	}
	return out, nil
}

// GetAccountingReceipt は領収書1件（明細つき）。
func (h *AccountingHandler) GetAccountingReceipt(ctx context.Context, req api.GetAccountingReceiptRequestObject) (api.GetAccountingReceiptResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	r, err := h.Svc.Receipt(ctx, a, req.Params.FiscalYearId, req.Id)
	if err != nil {
		return nil, err
	}
	item := receiptItem(r, true)
	can := r.CanDelete(a)
	item.CanDelete = &can
	return api.GetAccountingReceipt200JSONResponse(item), nil
}

// receiptFromBody は登録・直すの本文を、サービスの領収書にする。金額と明細は下書きでは省いてよい。
func receiptFromBody(b api.AccountingReceiptCreate) accountingapp.Receipt {
	r := accountingapp.Receipt{
		Source:        accountingdomain.Source(b.Source),
		DeptID:        b.DeptId.String(),
		Payee:         deref(b.Payee),
		Addressee:     deref(b.Addressee),
		DocumentKind:  derefDocumentKind(b.DocumentKind),
		PaymentKind:   string(b.PaymentKind),
		OriginalKind:  string(b.OriginalKind),
		PaperReceived: b.PaperReceived != nil && *b.PaperReceived,
	}
	if b.PayerPersonId != nil {
		r.PayerID = *b.PayerPersonId
	}
	if b.AmountYen != nil {
		r.Amount = *b.AmountYen
	}
	if b.PurchasedOn != nil {
		r.PurchasedOn = b.PurchasedOn.Format(time.DateOnly)
	}
	if b.Lines != nil {
		for i, l := range *b.Lines {
			r.Lines = append(r.Lines, accountingapp.ReceiptLine{
				Seq:       i + 1,
				Kind:      string(l.Kind),
				Name:      l.Name,
				Quantity:  deref(l.Quantity),
				UnitPrice: l.UnitPriceYen,
				Amount:    l.AmountYen,
				DeptID:    derefUUID(l.DeptId),
			})
		}
	}
	return r
}

// checkUploadedPDF は、添付の PDF が、この人が送ったものかを確かめる（ほかの人のファイルは付けられない）
func (h *AccountingHandler) checkUploadedPDF(ctx context.Context, a accountingapp.Actor, id uuid.UUID) error {
	f, err := h.Files.Get(ctx, a.PersonID, a.IsAdmin, id)
	if err != nil {
		return err
	}
	if f.OwnerID != a.PersonID || f.Kind != "pdf" {
		return accountingapp.ErrReceiptLine
	}
	return nil
}

// CreateAccountingReceipt は領収書を登録する（確認待ち）。PDF と基本の項目だけでよい。金額と明細は、あとで直して入れる。
func (h *AccountingHandler) CreateAccountingReceipt(ctx context.Context, req api.CreateAccountingReceiptRequestObject) (api.CreateAccountingReceiptResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	r := receiptFromBody(*b)
	// PDF は省いてもよい（下書き）。付けるときは、この人が送ったものだけ
	if b.FileId != nil {
		if err := h.checkUploadedPDF(ctx, a, *b.FileId); err != nil {
			return nil, err
		}
		r.FileID = *b.FileId
	}
	if r.PayerID == uuid.Nil {
		r.PayerID = a.PersonID
	}
	saved, err := h.Svc.RegisterReceipt(ctx, a, b.FiscalYearId, r)
	if err != nil {
		return nil, err
	}
	return api.CreateAccountingReceipt201JSONResponse{Id: saved.ID}, nil
}

// UpdateAccountingReceipt は、登録した本人が下書き・差し戻しの領収書を直す。
func (h *AccountingHandler) UpdateAccountingReceipt(ctx context.Context, req api.UpdateAccountingReceiptRequestObject) (api.UpdateAccountingReceiptResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	r := receiptFromBody(*b)
	if r.PayerID == uuid.Nil {
		r.PayerID = a.PersonID
	}
	if b.FileId != nil {
		if err := h.checkUploadedPDF(ctx, a, *b.FileId); err != nil {
			return nil, err
		}
		r.FileID = *b.FileId
	}
	if _, err := h.Svc.UpdateReceipt(ctx, a, b.FiscalYearId, req.Id, r); err != nil {
		return nil, err
	}
	return api.UpdateAccountingReceipt204Response{}, nil
}

// DeleteAccountingReceipt は、登録した本人が下書き・差し戻しの領収書を削除する。
func (h *AccountingHandler) DeleteAccountingReceipt(ctx context.Context, req api.DeleteAccountingReceiptRequestObject) (api.DeleteAccountingReceiptResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.Svc.DeleteReceipt(ctx, a, req.Params.FiscalYearId, req.Id); err != nil {
		return nil, err
	}
	return api.DeleteAccountingReceipt204Response{}, nil
}

// ReturnAccountingReceipt は確認待ちの領収書を、理由をつけて差し戻す。
func (h *AccountingHandler) ReturnAccountingReceipt(ctx context.Context, req api.ReturnAccountingReceiptRequestObject) (api.ReturnAccountingReceiptResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := h.Svc.ReturnReceipt(ctx, a, req.Params.FiscalYearId, req.Id, req.Body.Reason); err != nil {
		return nil, err
	}
	return api.ReturnAccountingReceipt204Response{}, nil
}

// derefDocumentKind は省けば領収書（書類の種類）
func derefDocumentKind(k *api.AccountingReceiptCreateDocumentKind) string {
	if k == nil {
		return ""
	}
	return string(*k)
}

// SubmitAccountingReceipt は下書きの領収書を確認待ちにする。
func (h *AccountingHandler) SubmitAccountingReceipt(ctx context.Context, req api.SubmitAccountingReceiptRequestObject) (api.SubmitAccountingReceiptResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	r, err := h.Svc.SubmitReceipt(ctx, a, req.Params.FiscalYearId, req.Id)
	if err != nil {
		return nil, err
	}
	return api.SubmitAccountingReceipt200JSONResponse(receiptItem(r, false)), nil
}

// SetAccountingReceiptPaperReceived は紙の原本を受け取ったかを残す。
func (h *AccountingHandler) SetAccountingReceiptPaperReceived(ctx context.Context, req api.SetAccountingReceiptPaperReceivedRequestObject) (api.SetAccountingReceiptPaperReceivedResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	r, err := h.Svc.SetPaperReceived(ctx, a, req.Params.FiscalYearId, req.Id, req.Body.Received)
	if err != nil {
		return nil, err
	}
	return api.SetAccountingReceiptPaperReceived200JSONResponse(receiptItem(r, false)), nil
}

// ConfirmAccountingReceipt は領収書を確定する。番号を返す。
func (h *AccountingHandler) ConfirmAccountingReceipt(ctx context.Context, req api.ConfirmAccountingReceiptRequestObject) (api.ConfirmAccountingReceiptResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	r, err := h.Svc.ConfirmReceipt(ctx, a, req.Params.FiscalYearId, req.Id)
	if err != nil {
		return nil, err
	}
	return api.ConfirmAccountingReceipt200JSONResponse{ReceiptNo: r.ReceiptNo}, nil
}

// derefUUID は省略できる部署の id を文字列にする（なければ空）
func derefUUID(u *uuid.UUID) string {
	if u == nil {
		return ""
	}
	return u.String()
}

// GetAccountingReceiptPdf は領収書の PDF を返す。見られる人（領収書の閲覧と同じ決まり）だけ。
func (h *AccountingHandler) GetAccountingReceiptPdf(ctx context.Context, req api.GetAccountingReceiptPdfRequestObject) (api.GetAccountingReceiptPdfResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	r, err := h.Svc.Receipt(ctx, a, req.Params.FiscalYearId, req.Id)
	if err != nil {
		return nil, err
	}
	if r.FileID == uuid.Nil {
		return nil, errors.New("receipt has no pdf")
	}
	data, _, err := h.Files.ReadForAccounting(ctx, r.FileID)
	if err != nil {
		return nil, err
	}
	return api.GetAccountingReceiptPdf200ApplicationpdfResponse{Body: bytes.NewReader(data), ContentLength: int64(len(data))}, nil
}

// ReadAccountingReceipt は、下書き・差し戻しの領収書の PDF を読み取り、候補を返す。保存はしない。
// 読み取れないとき（鍵がない・形が違う）は手で入力へ進めるように、その旨の問題を返す。
func (h *AccountingHandler) ReadAccountingReceipt(ctx context.Context, req api.ReadAccountingReceiptRequestObject) (api.ReadAccountingReceiptResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	r, err := h.Svc.Receipt(ctx, a, req.Params.FiscalYearId, req.Id)
	if err != nil {
		return nil, err
	}
	if r.Status == "confirmed" {
		return nil, accountingapp.ErrReceiptConfirmed
	}
	if r.CreatedBy != a.PersonID {
		return nil, accountingapp.ErrForbidden
	}
	pdf, _, err := h.Files.ReadForAccounting(ctx, r.FileID)
	if err != nil {
		return nil, err
	}
	s, err := h.Reader.ReadReceipt(ctx, pdf)
	if err != nil {
		return nil, err
	}
	out := api.ReadAccountingReceipt200JSONResponse{Payee: s.Payee, AmountYen: s.AmountYen}
	if s.PurchasedOn != "" {
		d, _ := time.Parse(time.DateOnly, s.PurchasedOn)
		od := openapi_types.Date{Time: d}
		out.PurchasedOn = &od
	}
	lines := make([]api.AccountingReceiptReadLine, 0, len(s.Lines))
	for _, l := range s.Lines {
		line := api.AccountingReceiptReadLine{Kind: l.Kind, Name: l.Name, AmountYen: l.Amount}
		if l.Quantity != "" {
			q := l.Quantity
			line.Quantity = &q
		}
		line.UnitPriceYen = l.UnitPrice
		lines = append(lines, line)
	}
	out.Lines = lines
	return out, nil
}

// ListAccountingAdvances は立替えた人ごとの合計を返す（会計の担当・管理者だけ）。
func (h *AccountingHandler) ListAccountingAdvances(ctx context.Context, req api.ListAccountingAdvancesRequestObject) (api.ListAccountingAdvancesResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	totals, err := h.Svc.Advances(ctx, a, req.Params.FiscalYearId)
	if err != nil {
		return nil, err
	}
	items := make([]api.AccountingAdvanceItem, 0, len(totals))
	for _, t := range totals {
		items = append(items, api.AccountingAdvanceItem{
			PayerPersonId: t.PayerID,
			PayerName:     t.PayerName,
			ReceiptCount:  t.Count,
			ConfirmedYen:  t.ConfirmedYen,
			WaitingYen:    t.WaitingYen,
			Receipts:      ptrOf(advanceReceipts(t.Receipts)),
		})
	}
	return api.ListAccountingAdvances200JSONResponse{Items: items}, nil
}

// advanceReceipts は立替の領収書を API の形にする
func advanceReceipts(rs []accountingapp.AdvanceReceipt) []api.AccountingAdvanceReceipt {
	out := make([]api.AccountingAdvanceReceipt, 0, len(rs))
	for _, r := range rs {
		item := api.AccountingAdvanceReceipt{
			Id:            r.ID,
			Payee:         r.Payee,
			AmountYen:     r.Amount,
			Status:        api.AccountingAdvanceReceiptStatus(r.Status),
			OriginalKind:  api.AccountingAdvanceReceiptOriginalKind(r.OriginalKind),
			PaperReceived: r.PaperReceived,
		}
		if r.PurchasedOn != "" {
			d := r.PurchasedOn
			item.PurchasedOn = &d
		}
		if r.ReceiptNo > 0 {
			n := r.ReceiptNo
			item.ReceiptNo = &n
		}
		out = append(out, item)
	}
	return out
}

// ptrOf は値のポインタ（省ける項目に入れるため）
func ptrOf[T any](v T) *T { return &v }

// ListAccountingCashFunds は部署ごとの後援会の現金を返す（会計の担当・管理者だけ）。
func (h *AccountingHandler) ListAccountingCashFunds(ctx context.Context, req api.ListAccountingCashFundsRequestObject) (api.ListAccountingCashFundsResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.Svc.CashFunds(ctx, a, req.Params.FiscalYearId)
	if err != nil {
		return nil, err
	}
	items := make([]api.AccountingCashFundItem, 0, len(rows))
	for _, r := range rows {
		items = append(items, api.AccountingCashFundItem{
			DeptId:       uuid.MustParse(r.DeptID),
			DeptName:     r.DeptName,
			ReceivedYen:  r.Received,
			UsedYen:      r.Used,
			RemainingYen: r.Remaining,
			Settled:      r.Settled,
			ReturnedYen:  settledYen(r.Settled, r.ReturnedYen),
			ReturnedOn:   settledOn(r.Settled, r.ReturnedOn),
		})
	}
	return api.ListAccountingCashFunds200JSONResponse{Items: items}, nil
}

// settledYen は精算ずみのときだけ戻した額を返す
func settledYen(settled bool, v int64) *int64 {
	if !settled {
		return nil
	}
	return &v
}

// settledOn は精算ずみのときだけ戻した日を返す
func settledOn(settled bool, v string) *string {
	if !settled {
		return nil
	}
	return &v
}

// RecordAccountingCashFund は、後援会から受け取った現金を記録する。
func (h *AccountingHandler) RecordAccountingCashFund(ctx context.Context, req api.RecordAccountingCashFundRequestObject) (api.RecordAccountingCashFundResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.Svc.RecordCashFund(ctx, a, req.Params.FiscalYearId, req.Body.DeptId.String(), req.Body.AmountYen, req.Body.ReceivedOn.Format(time.DateOnly)); err != nil {
		return nil, err
	}
	return api.RecordAccountingCashFund204Response{}, nil
}
