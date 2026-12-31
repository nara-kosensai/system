package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/privacy/domain"
)

// Extension は保存期限の延長の申請。
type Extension struct {
	ID           uuid.UUID
	FiscalYearID uuid.UUID
	Until        time.Time
	Reason       string
	Status       string
	RequestedBy  uuid.UUID
	RequestedAt  time.Time
	ApprovedBy   *uuid.UUID
	DecidedAt    *time.Time
}

// ExtensionStore は延長の読み書き。PostgreSQL 実装は adapter/out/pg にある。
type ExtensionStore interface {
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
	// FiscalYearRetainUntil は年度の今の保存期限（空なら nil）。年度がなければ domain.ErrExtensionNotFound。
	FiscalYearRetainUntil(ctx context.Context, fiscalYearID uuid.UUID) (*time.Time, error)
	InsertExtension(ctx context.Context, e Extension) error
	Extension(ctx context.Context, id uuid.UUID) (Extension, error)
	ListExtensions(ctx context.Context) ([]Extension, error)
	// DecideExtension は未決定の申請だけを決める。決めたら true。
	DecideExtension(ctx context.Context, id uuid.UUID, status string, approver *uuid.UUID, at time.Time) (bool, error)
	// SetRetainUntil は年度の保存期限を変える。
	SetRetainUntil(ctx context.Context, fiscalYearID uuid.UUID, until time.Time) error
}

// Extensions は保存期限の延長（19-FR-62）。申請した人と別の管理者が承認して初めて期限が延びる。
type Extensions struct {
	Store ExtensionStore
	Now   func() time.Time
}

// Request は延長を申請する。理由は必須、期限は今の期限より後。
func (x *Extensions) Request(ctx context.Context, by uuid.UUID, fiscalYearID uuid.UUID, until time.Time, reason string) (Extension, error) {
	cur, err := x.Store.FiscalYearRetainUntil(ctx, fiscalYearID)
	if err != nil {
		return Extension{}, err
	}
	now := x.Now()
	if err := domain.CheckExtension(reason, until, cur, now); err != nil {
		return Extension{}, err
	}
	e := Extension{ID: uuid.New(), FiscalYearID: fiscalYearID, Until: until, Reason: reason,
		Status: domain.ExtensionPending, RequestedBy: by, RequestedAt: now}
	if err := x.Store.InsertExtension(ctx, e); err != nil {
		return Extension{}, err
	}
	return e, nil
}

// List は延長の申請の一覧。
func (x *Extensions) List(ctx context.Context) ([]Extension, error) {
	return x.Store.ListExtensions(ctx)
}

// Approve は申請を承認し、年度の保存期限を延ばす。申請した人自身は承認できない。決定と期限の変更は同じトランザクション。
func (x *Extensions) Approve(ctx context.Context, by uuid.UUID, id uuid.UUID) error {
	e, err := x.Store.Extension(ctx, id)
	if err != nil {
		return err
	}
	if e.Status != domain.ExtensionPending {
		return domain.ErrExtensionDecided
	}
	if e.RequestedBy == by {
		return domain.ErrSelfApproval
	}
	return x.Store.InTx(ctx, func(ctx context.Context) error {
		ok, err := x.Store.DecideExtension(ctx, id, domain.ExtensionApproved, &by, x.Now())
		if err != nil {
			return err
		}
		if !ok {
			return domain.ErrExtensionDecided
		}
		return x.Store.SetRetainUntil(ctx, e.FiscalYearID, e.Until)
	})
}

// Reject は申請を却下する。期限は変わらない。
func (x *Extensions) Reject(ctx context.Context, id uuid.UUID) error {
	if _, err := x.Store.Extension(ctx, id); err != nil {
		return err
	}
	ok, err := x.Store.DecideExtension(ctx, id, domain.ExtensionRejected, nil, x.Now())
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrExtensionDecided
	}
	return nil
}
