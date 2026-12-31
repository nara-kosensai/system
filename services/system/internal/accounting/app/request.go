package app

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	domain "github.com/fumikun/hr/services/system/internal/accounting/domain"
)

// ErrRequestClosed は、融通の依頼が、もう受けるか断るかで決まっているとき。
var ErrRequestClosed = errors.New("transfer request is already decided")

// 融通の依頼の状態
const (
	RequestOpen     = "open"
	RequestAccepted = "accepted"
	RequestDeclined = "declined"
)

// TransferRequest は融通の依頼1件。受けたら、同じ金額の融通を予算の動きに記録する。
type TransferRequest struct {
	ID          uuid.UUID
	Source      domain.Source
	From        string
	To          string
	Amount      int64
	Reason      string
	Status      string
	RequestedBy uuid.UUID
	DecidedBy   uuid.UUID
	CreatedAt   time.Time
}

// RequestTransfer は融通を頼む。受け取る側の部長（その部署を見られる人）か、会計の担当・管理者が出せる。
func (s *Service) RequestTransfer(ctx context.Context, a Actor, fy uuid.UUID, src domain.Source, from, to string, amount int64, reason string) (TransferRequest, error) {
	if !src.Valid() {
		return TransferRequest{}, domain.ErrInvalidSource
	}
	if amount <= 0 {
		return TransferRequest{}, domain.ErrInvalidAmount
	}
	if from == to {
		return TransferRequest{}, domain.ErrSameDept
	}
	if from == domain.UnallocatedDept || to == domain.UnallocatedDept {
		return TransferRequest{}, domain.ErrInvalidMovement
	}
	sc, err := s.scopeOf(ctx, a, fy)
	if err != nil {
		return TransferRequest{}, err
	}
	if !sc.CanManage && !sc.Depts[to] {
		return TransferRequest{}, ErrForbidden
	}
	r := TransferRequest{ID: s.newID(), Source: src, From: from, To: to, Amount: amount, Reason: reason,
		Status: RequestOpen, RequestedBy: a.PersonID, CreatedAt: s.now()}
	err = s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.LockYear(ctx, fy); err != nil {
			return err
		}
		if err := s.requireSource(ctx, fy, src); err != nil {
			return err
		}
		return s.Store.InsertRequest(ctx, fy, r)
	})
	if err != nil {
		return TransferRequest{}, err
	}
	return r, nil
}

// Requests は融通の依頼の一覧。会計の担当・委員長・管理者は全部、部長は自分の部署が関わるものだけ。
func (s *Service) Requests(ctx context.Context, a Actor, fy uuid.UUID) ([]TransferRequest, error) {
	sc, err := s.scopeOf(ctx, a, fy)
	if err != nil {
		return nil, err
	}
	rows, err := s.Store.ListRequests(ctx, fy)
	if err != nil {
		return nil, err
	}
	if sc.All || sc.CanManage {
		return rows, nil
	}
	out := rows[:0]
	for _, r := range rows {
		if sc.Depts[r.To] || sc.Depts[r.From] {
			out = append(out, r)
		}
	}
	return out, nil
}

// AcceptRequest は融通の依頼を受ける。同じ金額の融通を、残りを確かめてから記録する。
func (s *Service) AcceptRequest(ctx context.Context, a Actor, fy, id uuid.UUID) error {
	if err := s.manage(ctx, a, fy); err != nil {
		return err
	}
	return s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.LockYear(ctx, fy); err != nil {
			return err
		}
		r, err := s.Store.Request(ctx, fy, id)
		if err != nil {
			return err
		}
		if r.Status != RequestOpen {
			return ErrRequestClosed
		}
		m := domain.Movement{Source: r.Source, Kind: domain.KindTransfer, From: r.From, To: r.To, Amount: r.Amount, Reason: r.Reason}
		l, err := s.Store.Ledger(ctx, fy)
		if err != nil {
			return err
		}
		if err := l.CheckMovement(m); err != nil {
			return err
		}
		row := MovementRow{ID: s.newID(), Movement: m, RequestedBy: r.RequestedBy, ConfirmedBy: a.PersonID, CreatedAt: s.now()}
		if err := s.Store.InsertMovement(ctx, fy, row); err != nil {
			return err
		}
		return s.Store.SetRequestDecided(ctx, fy, id, RequestAccepted, a.PersonID, s.now())
	})
}

// DeclineRequest は融通の依頼を断る（予算は動かさない）。
func (s *Service) DeclineRequest(ctx context.Context, a Actor, fy, id uuid.UUID) error {
	if err := s.manage(ctx, a, fy); err != nil {
		return err
	}
	return s.Store.InTx(ctx, func(ctx context.Context) error {
		r, err := s.Store.Request(ctx, fy, id)
		if err != nil {
			return err
		}
		if r.Status != RequestOpen {
			return ErrRequestClosed
		}
		return s.Store.SetRequestDecided(ctx, fy, id, RequestDeclined, a.PersonID, s.now())
	})
}
