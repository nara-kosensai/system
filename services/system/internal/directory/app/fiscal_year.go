package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// YearStore は年度の永続化（adapter/out/pg が実装）。見つからないときは domain.ErrNotFound を返す。
type YearStore interface {
	// CreateFiscalYear は年度を作る。同じ西暦の年度があれば domain.ErrFiscalYearExists
	CreateFiscalYear(ctx context.Context, fy domain.FiscalYear) error
	// FiscalYear は年度を一件読む
	FiscalYear(ctx context.Context, id uuid.UUID) (*domain.FiscalYear, error)
	// ListFiscalYears は年度の一覧（新しい順）
	ListFiscalYears(ctx context.Context) ([]domain.FiscalYear, error)
	// UpdateFiscalYear は名前・会期・準備期間・状態を書く（上書き）
	UpdateFiscalYear(ctx context.Context, fy domain.FiscalYear) error
	// SetCurrentFiscalYear は今の年度を一つに決める（ほかは外す）
	SetCurrentFiscalYear(ctx context.Context, id uuid.UUID) error
}

// FiscalYearPatch は年度の一部だけの変更。nil の項目は変えない（10-FR-01）。
// 準備期間は、値を入れたときだけ変わる（外すことはまだできない）。
type FiscalYearPatch struct {
	Days     *[]time.Time
	PrepFrom *time.Time
}

// CreateFiscalYear は年度を作る（管理者。10-FR-01）。状態は準備、今の年度ではない。作った年度を返す。
func (s *Service) CreateFiscalYear(ctx context.Context, isAdmin bool, number int, days []time.Time, prepFrom *time.Time) (domain.FiscalYear, error) {
	if !isAdmin {
		return domain.FiscalYear{}, domain.ErrForbidden
	}
	fy := domain.FiscalYear{ID: [16]byte(uuid.New()), Number: number, Days: days, PrepFrom: prepFrom,
		Status: domain.FiscalYearPrep, CreatedAt: s.Now()}
	if err := fy.Normalize(); err != nil {
		return domain.FiscalYear{}, err
	}
	if err := s.Years.CreateFiscalYear(ctx, fy); err != nil {
		return domain.FiscalYear{}, err
	}
	return fy, nil
}

// ListFiscalYears は年度の一覧を返す（ログインしていれば見られる。年度は個人情報ではない）。
func (s *Service) ListFiscalYears(ctx context.Context) ([]domain.FiscalYear, error) {
	return s.Years.ListFiscalYears(ctx)
}

// GetFiscalYear は年度を一件返す。
func (s *Service) GetFiscalYear(ctx context.Context, id uuid.UUID) (*domain.FiscalYear, error) {
	return s.Years.FiscalYear(ctx, id)
}

// UpdateFiscalYear は年度の会期・準備期間を変える（管理者。10-FR-01）。状態は ChangeFiscalYearStatus で変える。
func (s *Service) UpdateFiscalYear(ctx context.Context, isAdmin bool, id uuid.UUID, patch FiscalYearPatch) (*domain.FiscalYear, error) {
	if !isAdmin {
		return nil, domain.ErrForbidden
	}
	fy, err := s.Years.FiscalYear(ctx, id)
	if err != nil {
		return nil, err
	}
	if patch.Days != nil {
		fy.Days = *patch.Days
	}
	if patch.PrepFrom != nil {
		fy.PrepFrom = patch.PrepFrom
	}
	// 変えたあとの値で検査する（準備期間と会期の前後も）
	if err := fy.Normalize(); err != nil {
		return nil, err
	}
	if err := s.Years.UpdateFiscalYear(ctx, *fy); err != nil {
		return nil, err
	}
	return fy, nil
}

// ChangeFiscalYearStatus は年度の状態を変える（管理者。10-FR-01）。許される順だけ（domain.FiscalYear.TransitionTo）。
func (s *Service) ChangeFiscalYearStatus(ctx context.Context, isAdmin bool, id uuid.UUID, to domain.FiscalYearStatus) (*domain.FiscalYear, error) {
	if !isAdmin {
		return nil, domain.ErrForbidden
	}
	if !domain.ValidFiscalYearStatus(string(to)) {
		return nil, domain.ErrFiscalYearInvalid
	}
	fy, err := s.Years.FiscalYear(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := fy.TransitionTo(to); err != nil {
		return nil, err
	}
	if err := s.Years.UpdateFiscalYear(ctx, *fy); err != nil {
		return nil, err
	}
	return fy, nil
}

// MakeCurrentFiscalYear は今の年度を決める（管理者。10-FR-01）。今の年度は一つだけ。
func (s *Service) MakeCurrentFiscalYear(ctx context.Context, isAdmin bool, id uuid.UUID) error {
	if !isAdmin {
		return domain.ErrForbidden
	}
	return s.Years.SetCurrentFiscalYear(ctx, id)
}
