package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// Department は部門（10-FR-02）。Parent が nil なら部、あれば課。
type Department struct {
	ID     uuid.UUID
	Parent *uuid.UUID
	Name   string
	Sort   int
	// Active は、指定した年度での有効・無効（年度ごと）。一覧のときだけ入る
	Active bool
}

// StaffAssignment はスタッフの所属（10-FR-03）。人 × 年度 × 部門 × 役職。
type StaffAssignment struct {
	ID           uuid.UUID
	PersonID     uuid.UUID
	FiscalYearID uuid.UUID
	DepartmentID uuid.UUID
	Position     domain.Position
	CreatedAt    time.Time
}

// DeptStore は部門とスタッフの所属の永続化（adapter/out/pg が実装）。
type DeptStore interface {
	FiscalYearExists(ctx context.Context, id uuid.UUID) (bool, error)
	InsertDepartment(ctx context.Context, d Department) error
	Department(ctx context.Context, id uuid.UUID) (*Department, error)
	// Departments は全部門を、指定した年度の有効（既定は無効）つきで返す
	Departments(ctx context.Context, fiscalYearID uuid.UUID) ([]Department, error)
	SetDepartmentEdition(ctx context.Context, departmentID, fiscalYearID uuid.UUID, active bool) error
	IsDepartmentActive(ctx context.Context, departmentID, fiscalYearID uuid.UUID) (bool, error)
	InsertStaff(ctx context.Context, s StaffAssignment) error
	// DeleteStaff はスタッフの所属を消し、その人の ID を返す（なければ ok=false）
	DeleteStaff(ctx context.Context, id uuid.UUID) (personID uuid.UUID, ok bool, err error)
	StaffOf(ctx context.Context, fiscalYearID uuid.UUID, departmentID *uuid.UUID) ([]StaffAssignment, error)
	// StaffForRollover は from 年度のスタッフの所属を、to 年度の学年・部門の有効つきで返す（10-FR-04）
	StaffForRollover(ctx context.Context, from, to uuid.UUID) ([]RolloverRow, error)
	// CopyStaffIfAbsent は同じ所属がなければ入れる。入れたら true（10-FR-04）
	CopyStaffIfAbsent(ctx context.Context, s StaffAssignment) (bool, error)
}

// ErrDuplicateStaff は、同じ人・年度・部門の所属が既にあるとき（10-FR-03）
var ErrDuplicateStaff = errors.New("directory: staff assignment already exists")

// CreateDepartment は部門を作る（管理者。10-FR-02）。parent を指すと課になる。部の下の課までで、課の下には作れない。
func (s *Service) CreateDepartment(ctx context.Context, isAdmin bool, name string, parent *uuid.UUID) (uuid.UUID, error) {
	if !isAdmin {
		return uuid.Nil, domain.ErrForbidden
	}
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 50 {
		return uuid.Nil, &domain.RuleViolation{Rule: "invalid-department-name"}
	}
	if parent != nil {
		p, err := s.Depts.Department(ctx, *parent)
		if err != nil {
			return uuid.Nil, err
		}
		if p.Parent != nil {
			// 10-FR-02: 階層は部・課の二段まで
			return uuid.Nil, &domain.RuleViolation{Rule: "department-depth"}
		}
	}
	id := uuid.New()
	if err := s.Depts.InsertDepartment(ctx, Department{ID: id, Parent: parent, Name: name}); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

// Departments は年度ごとの部門の一覧を返す（管理者）。
func (s *Service) Departments(ctx context.Context, isAdmin bool, fiscalYearID uuid.UUID) ([]Department, error) {
	if !isAdmin {
		return nil, domain.ErrForbidden
	}
	return s.Depts.Departments(ctx, fiscalYearID)
}

// SetDepartmentActive は、年度ごとに部門を有効・無効にする（管理者。10-FR-02）。
func (s *Service) SetDepartmentActive(ctx context.Context, isAdmin bool, departmentID, fiscalYearID uuid.UUID, active bool) error {
	if !isAdmin {
		return domain.ErrForbidden
	}
	if _, err := s.Depts.Department(ctx, departmentID); err != nil {
		return err
	}
	if ok, err := s.Depts.FiscalYearExists(ctx, fiscalYearID); err != nil {
		return err
	} else if !ok {
		return domain.ErrNotFound
	}
	return s.Depts.SetDepartmentEdition(ctx, departmentID, fiscalYearID, active)
}

// AssignStaff はスタッフの所属を作る（管理者。10-FR-03）。部門は、その年度で有効なものだけ。
func (s *Service) AssignStaff(ctx context.Context, isAdmin bool, personID, fiscalYearID, departmentID uuid.UUID, position string) (uuid.UUID, error) {
	if !isAdmin {
		return uuid.Nil, domain.ErrForbidden
	}
	if !domain.ValidPosition(position) {
		return uuid.Nil, &domain.RuleViolation{Rule: "invalid-position", PersonID: [16]byte(personID)}
	}
	active, err := s.Depts.IsDepartmentActive(ctx, departmentID, fiscalYearID)
	if err != nil {
		return uuid.Nil, err
	}
	if !active {
		return uuid.Nil, &domain.RuleViolation{Rule: "department-inactive"}
	}
	id := uuid.New()
	if err := s.Depts.InsertStaff(ctx, StaffAssignment{ID: id, PersonID: personID, FiscalYearID: fiscalYearID,
		DepartmentID: departmentID, Position: domain.Position(position), CreatedAt: s.Now()}); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

// RemoveStaff はスタッフの所属を外す（管理者）。
func (s *Service) RemoveStaff(ctx context.Context, isAdmin bool, id uuid.UUID) error {
	if !isAdmin {
		return domain.ErrForbidden
	}
	_, ok, err := s.Depts.DeleteStaff(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrNotFound
	}
	return nil
}

// StaffOf は年度のスタッフの所属を返す（管理者）。部門で絞れる。
func (s *Service) StaffOf(ctx context.Context, isAdmin bool, fiscalYearID uuid.UUID, departmentID *uuid.UUID) ([]StaffAssignment, error) {
	if !isAdmin {
		return nil, domain.ErrForbidden
	}
	return s.Depts.StaffOf(ctx, fiscalYearID, departmentID)
}
