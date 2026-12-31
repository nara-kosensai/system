package app

import (
	"context"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/accounting/domain"
)

// CashFundRow は受け取った現金の記録1件
type CashFundRow struct {
	DeptID   string
	DeptName string
	Amount   int64
}

// CashFundDept は部署ごとの後援会の現金（受け取った・使った・残り）
type CashFundDept struct {
	DeptID    string
	DeptName  string
	Received  int64
	Used      int64
	Remaining int64
	// 精算ずみなら、戻した額と日
	Settled     bool
	ReturnedYen int64
	ReturnedOn  string
}

// CashFunds は部署ごとの後援会の現金を返す（会計の担当・管理者だけ）。使った額は、後援会の現金で払った領収書の、確定と確認待ち。
func (s *Service) CashFunds(ctx context.Context, a Actor, fy uuid.UUID) ([]CashFundDept, error) {
	if err := s.manage(ctx, a, fy); err != nil {
		return nil, err
	}
	rows, err := s.Store.CashFundRows(ctx, fy)
	if err != nil {
		return nil, err
	}
	all, err := s.Store.ListReceipts(ctx, fy)
	if err != nil {
		return nil, err
	}
	byDept := map[string]*CashFundDept{}
	get := func(id, name string) *CashFundDept {
		d := byDept[id]
		if d == nil {
			d = &CashFundDept{DeptID: id, DeptName: name}
			byDept[id] = d
		}
		return d
	}
	for _, r := range rows {
		d := get(r.DeptID, r.DeptName)
		d.Received += r.Amount
	}
	for _, r := range all {
		if r.PaymentKind != "cash_fund" || r.Status == "draft" || r.Status == "returned" {
			continue
		}
		d := get(r.DeptID, r.DeptName)
		d.Used += r.Amount
	}
	settled, err := s.Store.CashFundSettlements(ctx, fy)
	if err != nil {
		return nil, err
	}
	out := make([]CashFundDept, 0, len(byDept))
	for _, d := range byDept {
		d.Remaining = d.Received - d.Used
		if st, ok := settled[d.DeptID]; ok {
			d.Settled, d.ReturnedYen, d.ReturnedOn = true, st.ReturnedYen, st.ReturnedOn
		}
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DeptName < out[j].DeptName })
	return out, nil
}

// RecordCashFund は、後援会から受け取った現金を部署ごとに記録する（会計の担当・管理者だけ）。
func (s *Service) RecordCashFund(ctx context.Context, a Actor, fy uuid.UUID, dept string, amount int64, receivedOn string) error {
	if err := s.manage(ctx, a, fy); err != nil {
		return err
	}
	if dept == "" || dept == domain.UnallocatedDept || amount <= 0 || receivedOn == "" {
		return domain.ErrInvalidMovement
	}
	if _, err := time.Parse(time.DateOnly, receivedOn); err != nil {
		return domain.ErrInvalidMovement
	}
	return s.Store.InsertCashFund(ctx, fy, s.newID(), dept, amount, receivedOn, a.PersonID, s.now())
}
