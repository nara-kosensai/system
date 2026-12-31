package app

import (
	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/pdf"
	"os"

	"context"
	"errors"
	"github.com/fumikun/hr/services/system/internal/accounting/adapter/out/gemini"
	filesapp "github.com/fumikun/hr/services/system/internal/files/app"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/google/uuid"
	"github.com/google/wire"

	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/accounting/adapter/out/pg"
	accountingapp "github.com/fumikun/hr/services/system/internal/accounting/app"
	accountingdomain "github.com/fumikun/hr/services/system/internal/accounting/domain"
	"github.com/fumikun/hr/services/system/internal/api"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

// AccountingSet は会計の予算（計画書「予算の管理」）の Provider。
var AccountingSet = wire.NewSet(
	ProvideAccounting,
	wire.Struct(new(AccountingHandler), "*"),
	ProvideReceiptReader,
)

// ProvideReceiptReader は領収書の読み取り（今は Gemini）。鍵は環境変数 GEMINI_API_KEY から。
func ProvideReceiptReader() accountingapp.ReceiptReader {
	return gemini.New(os.Getenv("GEMINI_API_KEY"), os.Getenv("GEMINI_MODEL"), os.Getenv("GEMINI_ENDPOINT"))
}

// ProvideAccounting は予算のユースケースを組み立てる。
func ProvideAccounting(r *tx.PgxRunner, c clock.Clock, pdfc *pdf.Client, rec auditport.Recorder) *accountingapp.Service {
	return &accountingapp.Service{Store: pg.NewStore(r), Now: c.Now, PDF: pdfc, Audit: rec}
}

// AccountingHandler は /api/v1/accounting/budget。
type AccountingHandler struct {
	Svc    *accountingapp.Service
	Files  *filesapp.Service
	Reader accountingapp.ReceiptReader
}

// accountingActor は操作する人。動かせる範囲は、サービスが役割（会計の担当・委員長・部長）から決める。
func accountingActor(ctx context.Context) (accountingapp.Actor, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return accountingapp.Actor{}, errors.New("accounting: not authenticated")
	}
	return accountingapp.Actor{PersonID: by.PersonID, IsAdmin: by.IsAdmin}, nil
}

// accountingProblem は予算のエラーを応答に対応させる（problemOf から呼ぶ）。
func accountingProblem(err error) (status int, typ, title string, ok bool) {
	switch {
	case errors.Is(err, accountingapp.ErrForbidden):
		return http.StatusForbidden, "accounting-not-allowed", "not allowed to manage the budget", true
	case errors.Is(err, accountingapp.ErrNotAdmin):
		return http.StatusForbidden, "accounting-staff-admin-only", "only an administrator can assign accounting staff", true
	case errors.Is(err, accountingapp.ErrNotFound):
		return http.StatusNotFound, "budget-movement-not-found", "budget movement not found", true
	case errors.Is(err, accountingapp.ErrReaderUnavailable):
		return http.StatusServiceUnavailable, "receipt-reader-unavailable", "receipt reading is unavailable; enter the receipt by hand", true
	case errors.Is(err, accountingapp.ErrReadInvalid):
		return http.StatusUnprocessableEntity, "receipt-read-invalid", "the receipt reading did not match the expected shape", true
	case errors.Is(err, accountingapp.ErrReceiptReturned):
		return http.StatusConflict, "receipt-returned", "receipt is returned; fix and resubmit it first", true
	case errors.Is(err, accountingapp.ErrSelfConfirm):
		return http.StatusForbidden, "receipt-self-confirm", "cannot confirm your own receipt", true
	case errors.Is(err, accountingapp.ErrReceiptTotal):
		return http.StatusBadRequest, "receipt-total-mismatch", "lines do not add up to the receipt total", true
	case errors.Is(err, accountingapp.ErrReceiptLine):
		return http.StatusBadRequest, "receipt-line-invalid", "receipt line is invalid", true
	case errors.Is(err, accountingapp.ErrReceiptConfirmed):
		return http.StatusConflict, "receipt-already-confirmed", "receipt is already confirmed", true
	case errors.Is(err, accountingapp.ErrSubmitted):
		return http.StatusConflict, "receipt-already-submitted", "a receipt can be in only one submission", true
	case errors.Is(err, accountingapp.ErrCashFundNotSettled):
		return http.StatusConflict, "cash-fund-not-settled", "the cash fund is not settled yet, so the settlement form cannot be made", true
	case errors.Is(err, accountingapp.ErrSlipCopyNotForSource):
		return http.StatusConflict, "slip-copy-not-for-source", "the slip copy is only for submissions paid from sponsor aid", true
	case errors.Is(err, accountingapp.ErrNotEligible):
		return http.StatusBadRequest, "receipt-not-eligible", "only confirmed advance receipts with the original can be submitted", true
	case errors.Is(err, accountingapp.ErrCashFundSettled):
		return http.StatusConflict, "cash-fund-settled", "the cash fund is already settled", true
	case errors.Is(err, accountingapp.ErrCashFundPending):
		return http.StatusConflict, "cash-fund-pending", "some cash fund receipts are still waiting for confirmation", true
	case errors.Is(err, accountingapp.ErrSubmissionInvalid):
		return http.StatusBadRequest, "submission-invalid", "the title or pay date is invalid", true
	case errors.Is(err, accountingapp.ErrSubmissionRecorded):
		return http.StatusConflict, "submission-recorded", "the submission is already recorded and cannot be changed", true
	case errors.Is(err, accountingapp.ErrNoReceipts):
		return http.StatusBadRequest, "receipts-required", "choose at least one receipt", true
	case errors.Is(err, accountingapp.ErrPDFUnavailable):
		return http.StatusServiceUnavailable, "pdf-unavailable", "the PDF service is not configured", true
	case errors.Is(err, accountingapp.ErrReceiptNotDraft):
		return http.StatusConflict, "receipt-not-draft", "only a draft receipt can be submitted", true
	case errors.Is(err, accountingapp.ErrReceiptNotSubmitted):
		return http.StatusConflict, "receipt-not-submitted", "receipt is not submitted yet", true
	case errors.Is(err, accountingapp.ErrNotDraftable):
		return http.StatusConflict, "receipt-not-editable", "a submitted receipt cannot be edited until it is returned", true
	case errors.Is(err, accountingapp.ErrReceiptNotDeletable):
		return http.StatusConflict, "receipt-not-deletable", "a submitted receipt cannot be deleted", true
	case errors.Is(err, accountingapp.ErrReceiptIncomplete):
		return http.StatusBadRequest, "receipt-incomplete", "payee, date, amount, lines and PDF are required before submitting", true
	case errors.Is(err, accountingapp.ErrReceiptDuplicate):
		return http.StatusConflict, "receipt-duplicate", "the same receipt (PDF, or payee, date and amount) is already registered", true
	case errors.Is(err, accountingapp.ErrRequestClosed):
		return http.StatusConflict, "transfer-request-closed", "transfer request is already decided", true
	case errors.Is(err, accountingapp.ErrNotTransfer):
		return http.StatusConflict, "only-transfer-reversible", "only a transfer can be reversed", true
	case errors.Is(err, accountingapp.ErrSourceName):
		return http.StatusBadRequest, "budget-source-name-invalid", "the budget source name is empty, too long, duplicated, or the same as a default source", true
	case errors.Is(err, accountingapp.ErrSourceInUse):
		return http.StatusConflict, "budget-source-in-use", "the budget source is used by a movement, spend, receipt or transfer request and cannot be removed", true
	case errors.Is(err, accountingdomain.ErrInsufficient):
		return http.StatusConflict, "budget-insufficient", "amount exceeds the remaining budget", true
	case errors.Is(err, accountingdomain.ErrSameDept):
		return http.StatusBadRequest, "budget-same-department", "transfer must be between different departments", true
	case errors.Is(err, accountingdomain.ErrInvalidAmount), errors.Is(err, accountingdomain.ErrInvalidMovement), errors.Is(err, accountingdomain.ErrInvalidSource), errors.Is(err, accountingapp.ErrYokarikinInput):
		return http.StatusBadRequest, "invalid-budget", "invalid budget request", true
	}
	return 0, "", "", false
}

// GetAccountingBudget は年度の予算。会計の担当・委員長・管理者は全部。部長は自分の部署の行だけ（総額と未配当は返さない）。
func (h *AccountingHandler) GetAccountingBudget(ctx context.Context, req api.GetAccountingBudgetRequestObject) (api.GetAccountingBudgetResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	v, err := h.Svc.Budget(ctx, a, req.Params.FiscalYearId)
	if err != nil {
		return nil, err
	}
	sc := v.Scope
	visible := func(dept string) bool { return sc.All || sc.Depts[dept] }
	out := api.GetAccountingBudget200JSONResponse{Sources: []api.AccountingSourceBudget{}, Movements: []api.AccountingMovement{}}
	for _, si := range v.Sources {
		src := si.Source
		sb := api.AccountingSourceBudget{
			Source:      string(src),
			Name:        si.Name,
			Departments: []api.AccountingDeptBudget{},
		}
		if sc.All {
			total := v.Ledger.Total[src]
			unalloc := v.Ledger.Balance(src, accountingdomain.UnallocatedDept)
			sb.TotalYen = &total
			sb.UnallocatedYen = &unalloc
		}
		for _, dept := range departmentsOf(v.Ledger, src) {
			if !visible(dept.String()) {
				continue
			}
			sb.Departments = append(sb.Departments, api.AccountingDeptBudget{
				DeptId:       dept,
				DeptName:     v.DeptNames[dept.String()],
				AllocatedYen: v.Ledger.Allocated(src, dept.String()),
				TransferYen:  v.Ledger.Transferred(src, dept.String()),
				SpentYen:     v.Ledger.Spent(src, dept.String()),
				RemainingYen: v.Ledger.Balance(src, dept.String()),
				PendingYen:   v.Ledger.Pending(src, dept.String()),
			})
		}
		out.Sources = append(out.Sources, sb)
	}
	for _, row := range v.Movements {
		m := row.Movement
		if !sc.All && !visible(m.From) && !visible(m.To) {
			continue
		}
		am := api.AccountingMovement{
			Id:        row.ID,
			Source:    string(m.Source),
			Kind:      api.AccountingMovementKind(m.Kind),
			AmountYen: m.Amount,
			Reason:    m.Reason,
		}
		if m.To != accountingdomain.UnallocatedDept {
			to := uuid.MustParse(m.To)
			am.ToDeptId = &to
		}
		if m.From != accountingdomain.UnallocatedDept {
			from := uuid.MustParse(m.From)
			am.FromDeptId = &from
		}
		out.Movements = append(out.Movements, am)
	}
	return out, nil
}

// GetAccountingMe は、自分の会計の権限（メニューに会計を出すかを決める）。
func (h *AccountingHandler) GetAccountingMe(ctx context.Context, req api.GetAccountingMeRequestObject) (api.GetAccountingMeResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	sc, err := h.Svc.MyRole(ctx, a, req.Params.FiscalYearId)
	if err != nil {
		return nil, err
	}
	srcs, err := h.Svc.SourceList(ctx, req.Params.FiscalYearId)
	if err != nil {
		return nil, err
	}
	out := api.AccountingMe{CanManage: sc.CanManage, CanView: sc.All || len(sc.Depts) > 0, Sources: []api.AccountingSourceName{}}
	for _, si := range srcs {
		out.Sources = append(out.Sources, api.AccountingSourceName{Source: string(si.Source), Name: si.Name})
	}
	return api.GetAccountingMe200JSONResponse(out), nil
}

// PutAccountingSources は財源の総額と名前をまとめて決める（任意の財源の作成・名前・消去を含む）。
func (h *AccountingHandler) PutAccountingSources(ctx context.Context, req api.PutAccountingSourcesRequestObject) (api.PutAccountingSourcesResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	items := make([]accountingapp.SourceSetting, 0, len(b.Items))
	for _, it := range b.Items {
		si := accountingapp.SourceSetting{Total: it.TotalYen, Name: deref(it.Name)}
		if it.Source != nil {
			si.Source = accountingdomain.Source(*it.Source)
		}
		items = append(items, si)
	}
	var remove []accountingdomain.Source
	if b.Remove != nil {
		for _, r := range *b.Remove {
			remove = append(remove, accountingdomain.Source(r))
		}
	}
	if err := h.Svc.SetSources(ctx, a, b.FiscalYearId, items, remove); err != nil {
		return nil, err
	}
	return api.PutAccountingSources204Response{}, nil
}

// PutAccountingSourceTotal は財源の総額を決める。
func (h *AccountingHandler) PutAccountingSourceTotal(ctx context.Context, req api.PutAccountingSourceTotalRequestObject) (api.PutAccountingSourceTotalResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.Svc.SetSourceTotal(ctx, a, req.Body.FiscalYearId, accountingdomain.Source(req.Source), req.Body.TotalYen); err != nil {
		return nil, err
	}
	return api.PutAccountingSourceTotal204Response{}, nil
}

// CreateAccountingAllocation は未配当から部署へ配る。
func (h *AccountingHandler) CreateAccountingAllocation(ctx context.Context, req api.CreateAccountingAllocationRequestObject) (api.CreateAccountingAllocationResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	row, err := h.Svc.Allocate(ctx, a, b.FiscalYearId, accountingdomain.Source(b.Source), b.DeptId.String(), b.AmountYen, deref(b.Reason))
	if err != nil {
		return nil, err
	}
	return api.CreateAccountingAllocation201JSONResponse{Id: row.ID}, nil
}

// CreateAccountingReduction は部署の配当を減らして未配当へ戻す（配当の編集）。
func (h *AccountingHandler) CreateAccountingReduction(ctx context.Context, req api.CreateAccountingReductionRequestObject) (api.CreateAccountingReductionResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	row, err := h.Svc.Reduce(ctx, a, b.FiscalYearId, accountingdomain.Source(b.Source), b.DeptId.String(), b.AmountYen, deref(b.Reason))
	if err != nil {
		return nil, err
	}
	return api.CreateAccountingReduction201JSONResponse{Id: row.ID}, nil
}

// CreateAccountingTransfer は部署から部署へ融通する。
func (h *AccountingHandler) CreateAccountingTransfer(ctx context.Context, req api.CreateAccountingTransferRequestObject) (api.CreateAccountingTransferResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	row, err := h.Svc.Transfer(ctx, a, b.FiscalYearId, accountingdomain.Source(b.Source), b.FromDeptId.String(), b.ToDeptId.String(), b.AmountYen, deref(b.Reason))
	if err != nil {
		return nil, err
	}
	return api.CreateAccountingTransfer201JSONResponse{Id: row.ID}, nil
}

// ReverseAccountingTransfer は融通を取り消す（逆向きの融通を追記する）。
func (h *AccountingHandler) ReverseAccountingTransfer(ctx context.Context, req api.ReverseAccountingTransferRequestObject) (api.ReverseAccountingTransferResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	row, err := h.Svc.Reverse(ctx, a, req.Params.FiscalYearId, req.Id)
	if err != nil {
		return nil, err
	}
	return api.ReverseAccountingTransfer201JSONResponse{Id: row.ID}, nil
}

// CreateAccountingSpend は部署の支出を確定する。
func (h *AccountingHandler) CreateAccountingSpend(ctx context.Context, req api.CreateAccountingSpendRequestObject) (api.CreateAccountingSpendResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	id, err := h.Svc.ConfirmSpend(ctx, a, b.FiscalYearId, accountingdomain.Spend{Source: accountingdomain.Source(b.Source), Dept: b.DeptId.String(), Amount: b.AmountYen})
	if err != nil {
		return nil, err
	}
	return api.CreateAccountingSpend201JSONResponse{Id: id}, nil
}

// departmentsOf は、財源 src で動きや支出のある部署（順は出てきた順）。
func departmentsOf(l accountingdomain.Ledger, src accountingdomain.Source) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	var out []uuid.UUID
	add := func(s string) {
		if s == accountingdomain.UnallocatedDept {
			return
		}
		id := uuid.MustParse(s)
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, m := range l.Movements {
		if m.Source == src {
			add(m.From)
			add(m.To)
		}
	}
	for _, sp := range l.Spends {
		if sp.Source == src {
			add(sp.Dept)
		}
	}
	return out
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// ListAccountingStaff は年度の会計の担当。
func (h *AccountingHandler) ListAccountingStaff(ctx context.Context, req api.ListAccountingStaffRequestObject) (api.ListAccountingStaffResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	list, err := h.Svc.ListStaff(ctx, a, req.Params.FiscalYearId)
	if err != nil {
		return nil, err
	}
	out := api.ListAccountingStaff200JSONResponse{Items: []struct {
		DisplayName string             `json:"displayName"`
		PersonId    openapi_types.UUID `json:"personId"`
	}{}}
	for _, m := range list {
		out.Items = append(out.Items, struct {
			DisplayName string             `json:"displayName"`
			PersonId    openapi_types.UUID `json:"personId"`
		}{DisplayName: m.DisplayName, PersonId: m.PersonID})
	}
	return out, nil
}

// AddAccountingStaff は会計の担当を一人決める（管理者だけ）。
func (h *AccountingHandler) AddAccountingStaff(ctx context.Context, req api.AddAccountingStaffRequestObject) (api.AddAccountingStaffResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.Svc.AddStaff(ctx, a, req.Body.FiscalYearId, req.Body.PersonId); err != nil {
		return nil, err
	}
	return api.AddAccountingStaff204Response{}, nil
}

// RemoveAccountingStaff は会計の担当を外す（管理者だけ）。
func (h *AccountingHandler) RemoveAccountingStaff(ctx context.Context, req api.RemoveAccountingStaffRequestObject) (api.RemoveAccountingStaffResponseObject, error) {
	a, err := accountingActor(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.Svc.RemoveStaff(ctx, a, req.Params.FiscalYearId, req.PersonId); err != nil {
		return nil, err
	}
	return api.RemoveAccountingStaff204Response{}, nil
}
