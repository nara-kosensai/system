package app

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/accounting/domain"
)

var (
	// ErrCashFundSettled は、精算ずみの部署をもう一度精算しようとしたとき
	ErrCashFundSettled = errors.New("cash fund is already settled")
	// ErrCashFundPending は、後援会の現金の領収書がまだ確認待ちのとき（確定してから精算する）
	ErrCashFundPending = errors.New("cash fund has receipts waiting for confirmation")
)

// CashFundSettlement は精算の記録（戻した額と日）
type CashFundSettlement struct {
	DeptID      string
	ReturnedYen int64
	ReturnedOn  string
}

// SettleCashFund は部署の後援会の現金を精算する。戻す額 = 受け取った額 − 確定した領収書の合計（負なら追給）。
// 使った額が受け取った額を超えたときは、戻入の額を負（追給）として記録する。確認待ちが残っているとき、精算ずみのときは作らない。
func (s *Service) SettleCashFund(ctx context.Context, a Actor, fy uuid.UUID, deptID, returnedOn string) error {
	if err := s.manage(ctx, a, fy); err != nil {
		return err
	}
	if _, err := time.Parse("2006-01-02", returnedOn); err != nil {
		return domain.ErrInvalidMovement
	}
	funds, err := s.CashFunds(ctx, a, fy)
	if err != nil {
		return err
	}
	var dept *CashFundDept
	for i := range funds {
		if funds[i].DeptID == deptID {
			dept = &funds[i]
		}
	}
	if dept == nil {
		return ErrNotFound
	}
	settled, err := s.Store.CashFundSettlements(ctx, fy)
	if err != nil {
		return err
	}
	if _, ok := settled[deptID]; ok {
		return ErrCashFundSettled
	}
	all, err := s.Store.ListReceipts(ctx, fy)
	if err != nil {
		return err
	}
	var confirmed, waiting int64
	for _, r := range all {
		if r.PaymentKind != "cash_fund" || r.DeptID != deptID {
			continue
		}
		switch r.Status {
		case "confirmed":
			confirmed += r.Amount
		case "submitted":
			waiting++
		}
	}
	if waiting > 0 {
		return ErrCashFundPending
	}
	return s.Store.InsertCashFundSettlement(ctx, fy, CashFundSettlement{
		DeptID: deptID, ReturnedYen: dept.Received - confirmed, ReturnedOn: returnedOn,
	}, a.PersonID, s.now())
}
