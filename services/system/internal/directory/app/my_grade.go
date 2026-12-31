package app

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// MyGrade は、本人の今の年度の学年（10-FR-80）。
type MyGrade struct {
	CanRegister bool // 登録できるか（学生で、今の年度がある）
	Grade       int  // 0 は未登録
}

// MyGradeOf は、本人の今の年度の学年を返す。学生でない人・今の年度がないときは、登録できないと返す。
func (s *Service) MyGradeOf(ctx context.Context, personID uuid.UUID) (MyGrade, error) {
	ok, err := s.Store.IsStudent(ctx, personID)
	if err != nil || !ok {
		return MyGrade{}, err
	}
	year, err := s.Store.CurrentFiscalYearID(ctx)
	if errors.Is(err, domain.ErrNotFound) {
		return MyGrade{}, nil
	}
	if err != nil {
		return MyGrade{}, err
	}
	t, err := s.Store.PersonTerm(ctx, personID, year)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return MyGrade{}, err
	}
	return MyGrade{CanRegister: true, Grade: t.Grade}, nil
}

// SetMyGrade は、学生が自分の今の年度の学年を登録する（10-FR-80）。クラスと学科は変えない。
// 学生でない人は domain.ErrForbidden、1〜5 でない値は domain.ErrInvalidInput。
func (s *Service) SetMyGrade(ctx context.Context, personID uuid.UUID, grade int) error {
	if grade < 1 || grade > domain.LastGrade {
		return domain.ErrInvalidInput
	}
	ok, err := s.Store.IsStudent(ctx, personID)
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrForbidden
	}
	year, err := s.Store.CurrentFiscalYearID(ctx)
	if err != nil {
		return err
	}
	return s.Store.InTx(ctx, func(ctx context.Context) error {
		t, err := s.Store.PersonTerm(ctx, personID, year)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		t.Grade = grade
		return s.SetPersonTerm(ctx, personID, year, t)
	})
}
