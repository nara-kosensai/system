package app

import (
	"context"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// RolloverRow は、前年のスタッフの所属と、来年度へ写すための情報（10-FR-04）
type RolloverRow struct {
	PersonID     uuid.UUID
	DepartmentID uuid.UUID
	Position     domain.Position
	Affiliation  string
	FromGrade    int
	ToGrade      int
	DeptActive   bool // 来年度で部門が有効か
}

// RolloverResult は年度の切り替えの結果（件数）
type RolloverResult struct {
	Copied    int // 写した
	Graduated int // 卒業生なので写さなかった
	Inactive  int // 来年度で部門が無効なので写さなかった
	Existing  int // 来年度に同じ所属が既にあった
}

// StaffForRollover は、from 年度のスタッフの所属を、to 年度の学年と部門の有効つきで返す
func (s *Service) staffForRollover(ctx context.Context, from, to uuid.UUID) ([]RolloverRow, error) {
	return s.Depts.StaffForRollover(ctx, from, to)
}

// RollOverStaff は前年（from）のスタッフの所属を、来年度（to）へ写す（管理者。10-FR-04）。
// 卒業生（来年度の学年が最終学年を越える学生）は外す。来年度で無効な部門も写さない。
// 同じ所属が既にあれば、何もしない（何度実行してもよい）。
func (s *Service) RollOverStaff(ctx context.Context, isAdmin bool, from, to uuid.UUID) (RolloverResult, error) {
	var res RolloverResult
	if !isAdmin {
		return res, domain.ErrForbidden
	}
	if from == to {
		return res, &domain.RuleViolation{Rule: "rollover-same-year"}
	}
	for _, y := range []uuid.UUID{from, to} {
		ok, err := s.Depts.FiscalYearExists(ctx, y)
		if err != nil {
			return res, err
		}
		if !ok {
			return res, domain.ErrNotFound
		}
	}
	rows, err := s.staffForRollover(ctx, from, to)
	if err != nil {
		return res, err
	}
	now := s.Now()
	err = s.Store.InTx(ctx, func(ctx context.Context) error {
		for _, r := range rows {
			switch {
			case !r.DeptActive:
				res.Inactive++
				continue
			case domain.IsGraduate(r.Affiliation, r.FromGrade, r.ToGrade):
				res.Graduated++
				continue
			}
			ok, err := s.Depts.CopyStaffIfAbsent(ctx, StaffAssignment{ID: uuid.New(), PersonID: r.PersonID, FiscalYearID: to,
				DepartmentID: r.DepartmentID, Position: r.Position, CreatedAt: now})
			if err != nil {
				return err
			}
			if !ok {
				res.Existing++
				continue
			}
			res.Copied++
		}
		return nil
	})
	if err != nil {
		return res, err
	}
	return res, nil
}
