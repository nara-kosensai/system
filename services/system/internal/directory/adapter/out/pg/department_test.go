package pg_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/directory/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/directory/app"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// 部門・年度ごとの有効・スタッフの所属の往復（10-FR-02・03）。一意制約と外部キーの扱いも確かめる。
func TestDepartmentRoundTrip(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()

	year, person := uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, year); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'staff@example.test', '人', 'teacher')`, person); err != nil {
		t.Fatal(err)
	}
	bu := uuid.New()
	if err := s.InsertDepartment(ctx, app.Department{ID: bu, Name: "企画部"}); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.FiscalYearExists(ctx, year); err != nil || !ok {
		t.Fatalf("年度: %v %v", ok, err)
	}
	if err := s.SetDepartmentEdition(ctx, bu, year, true); err != nil {
		t.Fatal(err)
	}
	if active, _ := s.IsDepartmentActive(ctx, bu, year); !active {
		t.Fatal("有効になっていない")
	}
	list, err := s.Departments(ctx, year)
	if err != nil || len(list) != 1 || !list[0].Active {
		t.Fatalf("一覧: %+v %v", list, err)
	}

	st := app.StaffAssignment{ID: uuid.New(), PersonID: person, FiscalYearID: year, DepartmentID: bu, Position: domain.PositionHead}
	if err := s.InsertStaff(ctx, st); err != nil {
		t.Fatal(err)
	}
	dup := st
	dup.ID = uuid.New()
	if err := s.InsertStaff(ctx, dup); !errors.Is(err, app.ErrDuplicateStaff) {
		t.Fatalf("二重: %v", err)
	}
	orphan := st
	orphan.ID, orphan.PersonID = uuid.New(), uuid.New()
	if err := s.InsertStaff(ctx, orphan); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("人がいない: %v", err)
	}
	got, err := s.StaffOf(ctx, year, &bu)
	if err != nil || len(got) != 1 || got[0].Position != domain.PositionHead {
		t.Fatalf("所属: %+v %v", got, err)
	}
	if _, ok, err := s.DeleteStaff(ctx, st.ID); err != nil || !ok {
		t.Fatalf("削除: %v %v", ok, err)
	}
}

// 10-FR-04 の切り替えの材料（前年の所属・学年・来年度の部門の有効）を SQL で読めること
func TestStaffForRolloverSQL(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	from, to, person := uuid.New(), uuid.New(), uuid.New()
	for i, y := range []uuid.UUID{from, to} {
		if _, err := pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name) VALUES ($1, $2, '回')`, y, i+1); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'st@nara.kosen-ac.jp', '学生', 'student')`, person); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO person_term (person_id, fiscal_year_id, grade) VALUES ($1, $2, 5)`, person, from); err != nil {
		t.Fatal(err)
	}
	bu := uuid.New()
	if err := s.InsertDepartment(ctx, app.Department{ID: bu, Name: "企画部"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetDepartmentEdition(ctx, bu, to, true); err != nil {
		t.Fatal(err)
	}
	if err := s.InsertStaff(ctx, app.StaffAssignment{ID: uuid.New(), PersonID: person, FiscalYearID: from, DepartmentID: bu, Position: domain.PositionMember}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.StaffForRollover(ctx, from, to)
	if err != nil || len(rows) != 1 {
		t.Fatalf("材料: %+v %v", rows, err)
	}
	if rows[0].FromGrade != 5 || rows[0].ToGrade != 0 || !rows[0].DeptActive || rows[0].Affiliation != "student" {
		t.Fatalf("材料の中身: %+v", rows[0])
	}
	ok, err := s.CopyStaffIfAbsent(ctx, app.StaffAssignment{ID: uuid.New(), PersonID: person, FiscalYearID: to, DepartmentID: bu, Position: domain.PositionMember})
	if err != nil || !ok {
		t.Fatalf("写す: %v %v", ok, err)
	}
	ok, err = s.CopyStaffIfAbsent(ctx, app.StaffAssignment{ID: uuid.New(), PersonID: person, FiscalYearID: to, DepartmentID: bu, Position: domain.PositionMember})
	if err != nil || ok {
		t.Fatalf("二度目は写さない: %v %v", ok, err)
	}
}
