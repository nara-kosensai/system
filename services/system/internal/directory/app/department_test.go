package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// memDepts は DeptStore の試験用の店
type memDepts struct {
	years   map[uuid.UUID]bool
	depts   map[uuid.UUID]Department
	editing map[[2]uuid.UUID]bool
	staff   map[uuid.UUID]StaffAssignment
	// affiliation と grade は、切り替えの試験で使う人の情報
	affiliation map[uuid.UUID]string
	grade       map[[2]uuid.UUID]int
}

func newMemDepts() *memDepts {
	return &memDepts{years: map[uuid.UUID]bool{}, depts: map[uuid.UUID]Department{}, editing: map[[2]uuid.UUID]bool{}, staff: map[uuid.UUID]StaffAssignment{},
		affiliation: map[uuid.UUID]string{}, grade: map[[2]uuid.UUID]int{}}
}

func (m *memDepts) FiscalYearExists(_ context.Context, id uuid.UUID) (bool, error) {
	return m.years[id], nil
}
func (m *memDepts) InsertDepartment(_ context.Context, d Department) error {
	m.depts[d.ID] = d
	return nil
}
func (m *memDepts) Department(_ context.Context, id uuid.UUID) (*Department, error) {
	d, ok := m.depts[id]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return &d, nil
}
func (m *memDepts) Departments(_ context.Context, fy uuid.UUID) ([]Department, error) {
	var out []Department
	for _, d := range m.depts {
		d.Active = m.editing[[2]uuid.UUID{d.ID, fy}]
		out = append(out, d)
	}
	return out, nil
}
func (m *memDepts) SetDepartmentEdition(_ context.Context, d, fy uuid.UUID, active bool) error {
	m.editing[[2]uuid.UUID{d, fy}] = active
	return nil
}
func (m *memDepts) IsDepartmentActive(_ context.Context, d, fy uuid.UUID) (bool, error) {
	return m.editing[[2]uuid.UUID{d, fy}], nil
}
func (m *memDepts) InsertStaff(_ context.Context, s StaffAssignment) error {
	for _, o := range m.staff {
		if o.PersonID == s.PersonID && o.FiscalYearID == s.FiscalYearID && o.DepartmentID == s.DepartmentID {
			return ErrDuplicateStaff
		}
	}
	m.staff[s.ID] = s
	return nil
}
func (m *memDepts) DeleteStaff(_ context.Context, id uuid.UUID) (uuid.UUID, bool, error) {
	st, ok := m.staff[id]
	delete(m.staff, id)
	return st.PersonID, ok, nil
}
func (m *memDepts) StaffOf(_ context.Context, fy uuid.UUID, d *uuid.UUID) ([]StaffAssignment, error) {
	var out []StaffAssignment
	for _, s := range m.staff {
		if s.FiscalYearID == fy && (d == nil || s.DepartmentID == *d) {
			out = append(out, s)
		}
	}
	return out, nil
}

func ruleName(t *testing.T, err error) string {
	t.Helper()
	var rv *domain.RuleViolation
	if !errors.As(err, &rv) {
		t.Fatalf("rule violation expected, got %v", err)
	}
	return rv.Rule
}

// 10-FR-02・03: 部門は部と課の二段。年度で有効な部門にだけ、スタッフの所属を作れる。管理者だけ。
func TestDepartmentsAndStaff(t *testing.T) {
	ctx := context.Background()
	st := newMemDepts()
	svc := &Service{Store: newMem(), Now: time.Now, Depts: st}
	fy := uuid.New()
	st.years[fy] = true

	if _, err := svc.CreateDepartment(ctx, false, "企画部", nil); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("管理者でない作成: %v", err)
	}
	if _, err := svc.CreateDepartment(ctx, true, "  ", nil); ruleName(t, err) != "invalid-department-name" {
		t.Fatalf("空の名前: %v", err)
	}
	bu, err := svc.CreateDepartment(ctx, true, "企画部", nil)
	if err != nil {
		t.Fatal(err)
	}
	ka, err := svc.CreateDepartment(ctx, true, "会計課", &bu)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateDepartment(ctx, true, "下の下", &ka); ruleName(t, err) != "department-depth" {
		t.Fatalf("課の下の課: %v", err)
	}

	person := uuid.New()
	// 無効な年度の部門には所属を作れない
	if _, err := svc.AssignStaff(ctx, true, person, fy, bu, "head"); ruleName(t, err) != "department-inactive" {
		t.Fatalf("無効な部門: %v", err)
	}
	if err := svc.SetDepartmentActive(ctx, true, bu, fy, true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AssignStaff(ctx, true, person, fy, bu, "boss"); ruleName(t, err) != "invalid-position" {
		t.Fatalf("知らない役職: %v", err)
	}
	sid, err := svc.AssignStaff(ctx, true, person, fy, bu, "head")
	if err != nil {
		t.Fatalf("有効な部門の所属: %v", err)
	}
	// 1人が同じ部門に二重には入れない。別の部門（課）には入れる（10-FR-03: 複数の部門に属せる）
	if _, err := svc.AssignStaff(ctx, true, person, fy, bu, "member"); !errors.Is(err, ErrDuplicateStaff) {
		t.Fatalf("二重の所属: %v", err)
	}
	if err := svc.SetDepartmentActive(ctx, true, ka, fy, true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AssignStaff(ctx, true, person, fy, ka, "member"); err != nil {
		t.Fatalf("別の部門の所属: %v", err)
	}

	list, err := svc.StaffOf(ctx, true, fy, &bu)
	if err != nil || len(list) != 1 || list[0].Position != domain.PositionHead {
		t.Fatalf("部門で絞った一覧: %+v %v", list, err)
	}
	if err := svc.RemoveStaff(ctx, true, sid); err != nil {
		t.Fatal(err)
	}
	if err := svc.RemoveStaff(ctx, true, sid); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("二度目の削除: %v", err)
	}
	if _, err := svc.StaffOf(ctx, false, fy, nil); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("管理者でない一覧: %v", err)
	}
}

func (m *memDepts) StaffForRollover(_ context.Context, from, to uuid.UUID) ([]RolloverRow, error) {
	var out []RolloverRow
	for _, s := range m.staff {
		if s.FiscalYearID != from {
			continue
		}
		out = append(out, RolloverRow{PersonID: s.PersonID, DepartmentID: s.DepartmentID, Position: s.Position,
			Affiliation: m.affiliation[s.PersonID], FromGrade: m.grade[[2]uuid.UUID{s.PersonID, from}],
			ToGrade: m.grade[[2]uuid.UUID{s.PersonID, to}], DeptActive: m.editing[[2]uuid.UUID{s.DepartmentID, to}]})
	}
	return out, nil
}

func (m *memDepts) CopyStaffIfAbsent(_ context.Context, s StaffAssignment) (bool, error) {
	for _, o := range m.staff {
		if o.PersonID == s.PersonID && o.FiscalYearID == s.FiscalYearID && o.DepartmentID == s.DepartmentID {
			return false, nil
		}
	}
	m.staff[s.ID] = s
	return true, nil
}

// 10-FR-04: 前年のスタッフを来年度へ写す。卒業生と、来年度で無効な部門は写さない。何度やってもよい。
func TestRollOverStaff(t *testing.T) {
	ctx := context.Background()
	st := newMemDepts()
	svc := &Service{Store: newMem(), Now: time.Now, Depts: st}
	from, to := uuid.New(), uuid.New()
	st.years[from], st.years[to] = true, true
	bu, ka := uuid.New(), uuid.New()
	st.depts[bu] = Department{ID: bu, Name: "企画部"}
	st.depts[ka] = Department{ID: ka, Name: "会計課"}
	// 前年は両方有効。来年度は bu だけ有効（ka は無効）
	st.editing[[2]uuid.UUID{bu, from}], st.editing[[2]uuid.UUID{ka, from}] = true, true
	st.editing[[2]uuid.UUID{bu, to}] = true

	senior, junior, teacher := uuid.New(), uuid.New(), uuid.New()
	st.affiliation = map[uuid.UUID]string{senior: "student", junior: "student", teacher: "teacher"}
	st.grade = map[[2]uuid.UUID]int{{senior, from}: 5, {junior, from}: 2, {teacher, from}: 0}
	for _, p := range []uuid.UUID{senior, junior, teacher} {
		if _, err := svc.AssignStaff(ctx, true, p, from, bu, "member"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.AssignStaff(ctx, true, junior, from, ka, "member"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RollOverStaff(ctx, false, from, to); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("管理者でない切り替え: %v", err)
	}
	if _, err := svc.RollOverStaff(ctx, true, from, from); err == nil {
		t.Fatal("同じ年度への切り替えは拒む")
	}
	res, err := svc.RollOverStaff(ctx, true, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if res.Copied != 2 || res.Graduated != 1 || res.Inactive != 1 || res.Existing != 0 {
		t.Fatalf("結果: %+v", res)
	}
	// もう一度やっても増えない（既にある所属は数えるだけ）
	again, err := svc.RollOverStaff(ctx, true, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if again.Copied != 0 || again.Existing != 2 {
		t.Fatalf("二度目: %+v", again)
	}
}
