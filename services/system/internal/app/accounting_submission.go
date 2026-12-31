package app

import (
	"bytes"
	"context"

	"github.com/google/uuid"

	accountingapp "github.com/fumikun/hr/services/system/internal/accounting/app"
	"github.com/fumikun/hr/services/system/internal/api"
)

// ListAccountingSubmissionCandidates は提出に選べる立替の領収書を返す（選べない理由つき）
func (h *AccountingHandler) ListAccountingSubmissionCandidates(ctx context.Context, req api.ListAccountingSubmissionCandidatesRequestObject) (api.ListAccountingSubmissionCandidatesResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	cands, err := h.Svc.SubmissionCandidates(ctx, a, req.Params.FiscalYearId)
	if err != nil {
		return nil, err
	}
	items := make([]api.AccountingSubmissionCandidate, 0, len(cands))
	for _, c := range cands {
		items = append(items, api.AccountingSubmissionCandidate{
			Id:          c.Receipt.ID,
			ReceiptNo:   c.Receipt.ReceiptNo,
			Payee:       c.Receipt.Payee,
			PayerName:   c.Receipt.PayerName,
			PurchasedOn: c.Receipt.PurchasedOn,
			Amount:      c.Receipt.Amount,
			Eligible:    c.Eligible,
			Reason:      c.Reason,
		})
	}
	return api.ListAccountingSubmissionCandidates200JSONResponse{Items: items}, nil
}

// ListAccountingSubmissions は年度の提出の一覧
func (h *AccountingHandler) ListAccountingSubmissions(ctx context.Context, req api.ListAccountingSubmissionsRequestObject) (api.ListAccountingSubmissionsResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.Svc.Submissions(ctx, a, req.Params.FiscalYearId)
	if err != nil {
		return nil, err
	}
	items := make([]api.AccountingSubmissionItem, 0, len(rows))
	for _, r := range rows {
		items = append(items, api.AccountingSubmissionItem{
			Id:           r.ID,
			Title:        r.Title,
			CreatedOn:    r.CreatedOn,
			PayOn:        r.PayOn,
			Recorded:     r.Recorded,
			ReceiptCount: r.ReceiptCount,
			AmountYen:    r.AmountYen,
		})
	}
	return api.ListAccountingSubmissions200JSONResponse{Items: items}, nil
}

// CreateAccountingSubmission は選んだ領収書を1回の提出にまとめる
func (h *AccountingHandler) CreateAccountingSubmission(ctx context.Context, req api.CreateAccountingSubmissionRequestObject) (api.CreateAccountingSubmissionResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	title := ""
	if req.Body.Title != nil {
		title = *req.Body.Title
	}
	payOn := ""
	if req.Body.PayOn != nil {
		payOn = *req.Body.PayOn
	}
	id, err := h.Svc.CreateSubmission(ctx, a, req.Params.FiscalYearId, title, payOn, req.Body.ReceiptIds)
	if err != nil {
		return nil, err
	}
	return api.CreateAccountingSubmission201JSONResponse{Id: id}, nil
}

// GetAccountingSubmissionStatement は明細書の PDF
func (h *AccountingHandler) GetAccountingSubmissionStatement(ctx context.Context, req api.GetAccountingSubmissionStatementRequestObject) (api.GetAccountingSubmissionStatementResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	data, _, err := h.Svc.StatementPDF(ctx, a, req.Params.FiscalYearId, req.Id)
	if err != nil {
		return nil, err
	}
	return api.GetAccountingSubmissionStatement200ApplicationpdfResponse{Body: bytes.NewReader(data), ContentLength: int64(len(data))}, nil
}

// GetAccountingSubmissionPayeeAmounts は立替者ごとの金額の PDF
func (h *AccountingHandler) GetAccountingSubmissionPayeeAmounts(ctx context.Context, req api.GetAccountingSubmissionPayeeAmountsRequestObject) (api.GetAccountingSubmissionPayeeAmountsResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	data, _, err := h.Svc.PayeeAmountPDF(ctx, a, req.Params.FiscalYearId, req.Id)
	if err != nil {
		return nil, err
	}
	return api.GetAccountingSubmissionPayeeAmounts200ApplicationpdfResponse{Body: bytes.NewReader(data), ContentLength: int64(len(data))}, nil
}

// RecordAccountingSubmission は提出を記録する（中身は変えられなくなる）
func (h *AccountingHandler) RecordAccountingSubmission(ctx context.Context, req api.RecordAccountingSubmissionRequestObject) (api.RecordAccountingSubmissionResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.Svc.RecordSubmission(ctx, a, req.Params.FiscalYearId, req.Id); err != nil {
		return nil, err
	}
	return api.RecordAccountingSubmission204Response{}, nil
}

// SettleAccountingCashFund は部署の後援会の現金を精算する（戻す額と日を記録する）
func (h *AccountingHandler) SettleAccountingCashFund(ctx context.Context, req api.SettleAccountingCashFundRequestObject) (api.SettleAccountingCashFundResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.Svc.SettleCashFund(ctx, a, req.Params.FiscalYearId, req.DeptId.String(), req.Body.ReturnedOn); err != nil {
		return nil, err
	}
	return api.SettleAccountingCashFund204Response{}, nil
}

// GetAccountingSubmission は提出の詳細（領収書と、立替えた人ごとの金額）
func (h *AccountingHandler) GetAccountingSubmission(ctx context.Context, req api.GetAccountingSubmissionRequestObject) (api.GetAccountingSubmissionResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	doc, err := h.Svc.Submission(ctx, a, req.Params.FiscalYearId, req.Id)
	if err != nil {
		return nil, err
	}
	receipts := make([]api.AccountingSubmissionReceipt, 0, len(doc.Receipts))
	for _, r := range doc.Receipts {
		receipts = append(receipts, api.AccountingSubmissionReceipt{
			Id:          r.ID,
			ReceiptNo:   r.ReceiptNo,
			Payee:       r.Payee,
			PayerName:   r.PayerName,
			PurchasedOn: r.PurchasedOn,
			AmountYen:   r.Amount,
		})
	}
	totals := doc.PayeeTotals()
	payees := make([]api.AccountingSubmissionPayee, 0, len(totals))
	for _, t := range totals {
		payees = append(payees, api.AccountingSubmissionPayee{PayerName: t.PayerName, ReceiptCount: t.Count, AmountYen: t.AmountYen})
	}
	return api.GetAccountingSubmission200JSONResponse{
		Id:           doc.Row.ID,
		Title:        doc.Row.Title,
		CreatedOn:    doc.Row.CreatedOn,
		PayOn:        doc.Row.PayOn,
		Recorded:     doc.Row.Recorded,
		ReceiptCount: doc.Row.ReceiptCount,
		AmountYen:    doc.Row.AmountYen,
		SlipCopy:     accountingapp.SlipCopyAllowed(doc),
		Receipts:     receipts,
		Payees:       payees,
	}, nil
}

// UpdateAccountingSubmission は作成中の提出を変える
func (h *AccountingHandler) UpdateAccountingSubmission(ctx context.Context, req api.UpdateAccountingSubmissionRequestObject) (api.UpdateAccountingSubmissionResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.Svc.UpdateSubmission(ctx, a, req.Params.FiscalYearId, req.Id, req.Body.Title, req.Body.PayOn, req.Body.ReceiptIds); err != nil {
		return nil, err
	}
	return api.UpdateAccountingSubmission204Response{}, nil
}

// GetAccountingSubmissionNumberedReceipts は領収書を番号順にまとめた PDF
func (h *AccountingHandler) GetAccountingSubmissionNumberedReceipts(ctx context.Context, req api.GetAccountingSubmissionNumberedReceiptsRequestObject) (api.GetAccountingSubmissionNumberedReceiptsResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	read := func(ctx context.Context, fileID uuid.UUID) ([]byte, error) {
		data, _, err := h.Files.ReadForAccounting(ctx, fileID)
		return data, err
	}
	data, _, err := h.Svc.NumberedReceiptsPDF(ctx, a, req.Params.FiscalYearId, req.Id, read)
	if err != nil {
		return nil, err
	}
	return api.GetAccountingSubmissionNumberedReceipts200ApplicationpdfResponse{Body: bytes.NewReader(data), ContentLength: int64(len(data))}, nil
}

// GetAccountingSubmissionSlipCopy は支出伝票の書き写し用の一覧（PDF）
func (h *AccountingHandler) GetAccountingSubmissionSlipCopy(ctx context.Context, req api.GetAccountingSubmissionSlipCopyRequestObject) (api.GetAccountingSubmissionSlipCopyResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	data, _, err := h.Svc.SlipCopyPDF(ctx, a, req.Params.FiscalYearId, req.Id)
	if err != nil {
		return nil, err
	}
	return api.GetAccountingSubmissionSlipCopy200ApplicationpdfResponse{Body: bytes.NewReader(data), ContentLength: int64(len(data))}, nil
}

// GetAccountingCashFundForm は預り金の様式2（支出依頼書）を Excel で返す（会計の担当・管理者だけ）
func (h *AccountingHandler) GetAccountingCashFundForm(ctx context.Context, req api.GetAccountingCashFundFormRequestObject) (api.GetAccountingCashFundFormResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	data, _, err := h.Svc.CashFundForm(ctx, a, req.Params.FiscalYearId, req.DeptId.String(), accountingapp.CashFundFormInput{})
	if err != nil {
		return nil, err
	}
	return api.GetAccountingCashFundForm200ApplicationvndOpenxmlformatsOfficedocumentSpreadsheetmlSheetResponse{Body: bytes.NewReader(data), ContentLength: int64(len(data))}, nil
}

// GetAccountingClosing は決算（財源と部署ごとの予算・実績・差）
func (h *AccountingHandler) GetAccountingClosing(ctx context.Context, req api.GetAccountingClosingRequestObject) (api.GetAccountingClosingResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	v, err := h.Svc.Closing(ctx, a, req.Params.FiscalYearId)
	if err != nil {
		return nil, err
	}
	out := api.AccountingClosing{
		Pending:         v.Warnings.Pending,
		Returned:        v.Warnings.Returned,
		UnsettledPayers: v.Warnings.UnsettledPayers,
		ConfirmedCount:  v.ConfirmedCount,
		Sources:         []api.AccountingClosingSource{},
	}
	for _, s := range v.Sources {
		src := api.AccountingClosingSource{
			Source: string(s.Source), Label: s.Label,
			BudgetYen: s.Budget, ActualYen: s.Actual, DiffYen: s.Diff,
			Depts: []api.AccountingClosingLine{},
		}
		for _, d := range s.Depts {
			src.Depts = append(src.Depts, api.AccountingClosingLine{
				DeptId: d.DeptID, Name: d.Name,
				BudgetYen: d.Budget, ActualYen: d.Actual, DiffYen: d.Diff,
			})
		}
		out.Sources = append(out.Sources, src)
	}
	return api.GetAccountingClosing200JSONResponse(out), nil
}

// GetAccountingClosingSpends は確定した領収書の一覧（Excel）
func (h *AccountingHandler) GetAccountingClosingSpends(ctx context.Context, req api.GetAccountingClosingSpendsRequestObject) (api.GetAccountingClosingSpendsResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	data, _, err := h.Svc.ClosingSpendsXLSX(ctx, a, req.Params.FiscalYearId)
	if err != nil {
		return nil, err
	}
	return api.GetAccountingClosingSpends200ApplicationvndOpenxmlformatsOfficedocumentSpreadsheetmlSheetResponse{Body: bytes.NewReader(data), ContentLength: int64(len(data))}, nil
}

// GetAccountingClosingPDF は決算の要約（PDF）
func (h *AccountingHandler) GetAccountingClosingPDF(ctx context.Context, req api.GetAccountingClosingPDFRequestObject) (api.GetAccountingClosingPDFResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	data, _, err := h.Svc.ClosingPDF(ctx, a, req.Params.FiscalYearId)
	if err != nil {
		return nil, err
	}
	return api.GetAccountingClosingPDF200ApplicationpdfResponse{Body: bytes.NewReader(data), ContentLength: int64(len(data))}, nil
}

// GetAccountingYokarikinBlank は預り金の様式1〜3の空の Excel（会計の担当・管理者だけ）
func (h *AccountingHandler) GetAccountingYokarikinBlank(ctx context.Context, req api.GetAccountingYokarikinBlankRequestObject) (api.GetAccountingYokarikinBlankResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	data, _, err := h.Svc.YokarikinBlank(ctx, a, req.Params.FiscalYearId)
	if err != nil {
		return nil, err
	}
	return api.GetAccountingYokarikinBlank200ApplicationvndOpenxmlformatsOfficedocumentSpreadsheetmlSheetResponse{Body: bytes.NewReader(data), ContentLength: int64(len(data))}, nil
}

// PostAccountingCashFundForm は預り金の様式2を、件名と概算の内訳で埋めた Excel（会計の担当・管理者だけ）
func (h *AccountingHandler) PostAccountingCashFundForm(ctx context.Context, req api.PostAccountingCashFundFormRequestObject) (api.PostAccountingCashFundFormResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	in := accountingapp.CashFundFormInput{}
	if req.Body != nil {
		if req.Body.Title != nil {
			in.Title = *req.Body.Title
		}
		in.Mode = string(req.Body.Mode)
		if req.Body.Date != nil {
			in.Date = req.Body.Date.String()
		}
		if req.Body.PayeeName != nil {
			in.PayeeName = *req.Body.PayeeName
		}
		if req.Body.Estimates != nil {
			for _, e := range *req.Body.Estimates {
				in.Estimates = append(in.Estimates, accountingapp.FormItem{Name: e.Name, AmountYen: e.AmountYen})
			}
		}
	}
	data, _, err := h.Svc.CashFundForm(ctx, a, req.Params.FiscalYearId, req.DeptId.String(), in)
	if err != nil {
		return nil, err
	}
	return api.PostAccountingCashFundForm200ApplicationvndOpenxmlformatsOfficedocumentSpreadsheetmlSheetResponse{Body: bytes.NewReader(data), ContentLength: int64(len(data))}, nil
}

// PostAccountingYokarikinTransfer は預り金の様式1（振替依頼書）を、入れた値で埋めた Excel（会計の担当・管理者だけ）
func (h *AccountingHandler) PostAccountingYokarikinTransfer(ctx context.Context, req api.PostAccountingYokarikinTransferRequestObject) (api.PostAccountingYokarikinTransferResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, accountingapp.ErrYokarikinInput
	}
	data, _, err := h.Svc.TransferForm(ctx, a, req.Params.FiscalYearId, accountingapp.TransferFormInput{
		Date: req.Body.Date.String(), Count: req.Body.Count, AmountYen: req.Body.AmountYen,
	})
	if err != nil {
		return nil, err
	}
	return api.PostAccountingYokarikinTransfer200ApplicationvndOpenxmlformatsOfficedocumentSpreadsheetmlSheetResponse{Body: bytes.NewReader(data), ContentLength: int64(len(data))}, nil
}

// PostAccountingYokarikinInvoice は預り金の様式3（請求書払）を、入れた値で埋めた Excel（会計の担当・管理者だけ）
func (h *AccountingHandler) PostAccountingYokarikinInvoice(ctx context.Context, req api.PostAccountingYokarikinInvoiceRequestObject) (api.PostAccountingYokarikinInvoiceResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, accountingapp.ErrYokarikinInput
	}
	data, _, err := h.Svc.InvoiceForm(ctx, a, req.Params.FiscalYearId, accountingapp.InvoiceFormInput{
		Date: req.Body.Date.String(), Title: req.Body.Title, BilledYen: req.Body.BilledYen,
		FeeYen: req.Body.FeeYen, Payee: req.Body.Payee, ByTransfer: req.Body.ByTransfer,
	})
	if err != nil {
		return nil, err
	}
	return api.PostAccountingYokarikinInvoice200ApplicationvndOpenxmlformatsOfficedocumentSpreadsheetmlSheetResponse{Body: bytes.NewReader(data), ContentLength: int64(len(data))}, nil
}
