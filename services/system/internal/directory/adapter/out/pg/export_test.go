package pg_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/directory/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/directory/app"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

func TestExportQueries(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}

	year := uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, year)
	orgA, orgB := uuid.New(), uuid.New()
	if err := s.CreateOrganization(ctx, app.Organization{ID: orgA, Name: "2年1組", Kind: "class"}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateOrganization(ctx, app.Organization{ID: orgB, Name: "模擬店", Kind: "club"}); err != nil {
		t.Fatal(err)
	}
	pA, pB := uuid.New(), uuid.New()
	if err := s.CreateParticipation(ctx, app.Participation{ID: pA, OrganizationID: orgA, FiscalYearID: year, Kind: domain.KindExhibit, Name: "展示",
		Participation: domain.Participation{Status: domain.Applied}}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateParticipation(ctx, app.Participation{ID: pB, OrganizationID: orgB, FiscalYearID: year, Kind: domain.KindShop, Name: "焼きそば",
		Participation: domain.Participation{Status: domain.Applied}}); err != nil {
		t.Fatal(err)
	}

	yamada, sato, tanaka, suzuki, teacher := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO person (id, email, display_name, kana, affiliation, student_no) VALUES
		($1, 'y@example.test', '山田', 'やまだ', 'student', '24001'),
		($2, 's@example.test', '佐藤', 'さとう', 'student', NULL),
		($3, 't@example.test', '田中', 'たなか', 'student', NULL),
		($4, 'z@example.test', '鈴木', 'すずき', 'student', NULL),
		($5, 'k@example.test', '先生', NULL, 'teacher', NULL)`, yamada, sato, tanaka, suzuki, teacher)
	exec(`INSERT INTO person_term (person_id, fiscal_year_id, grade, class_name, department) VALUES ($1, $2, 2, '2組', '情報')`, yamada, year)
	if err := s.AddMembership(ctx, app.Membership{ID: uuid.New(), ParticipationID: pA, PersonID: yamada, Role: domain.RoleMember}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddMembership(ctx, app.Membership{ID: uuid.New(), ParticipationID: pB, PersonID: yamada, Role: domain.RoleCook}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddMembership(ctx, app.Membership{ID: uuid.New(), ParticipationID: pB, PersonID: sato, Role: domain.RoleSeller}); err != nil {
		t.Fatal(err)
	}
	dept := uuid.New()
	exec(`INSERT INTO department (id, name, sort) VALUES ($1, '総務部', 0)`, dept)
	exec(`INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position) VALUES ($1, $2, $3, $4, 'chair')`,
		uuid.New(), tanaka, year, dept)

	// 人の書き出し: 所属かスタッフのある人、全員
	people, err := s.ExportPeople(ctx, year, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(people) != 3 {
		t.Fatalf("所属かスタッフの人 %d 人（want 3）: %+v", len(people), people)
	}
	var yamadaRow app.PersonRow
	for _, p := range people {
		if p.ID == yamada {
			yamadaRow = p
		}
	}
	if yamadaRow.Grade == nil || *yamadaRow.Grade != 2 || yamadaRow.ClassName == nil || *yamadaRow.ClassName != "2組" ||
		yamadaRow.Department == nil || *yamadaRow.Department != "情報" || yamadaRow.StudentNo != "24001" || yamadaRow.Kana != "やまだ" {
		t.Fatalf("人の列: %+v", yamadaRow)
	}
	all, err := s.ExportPeople(ctx, year, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 5 {
		t.Fatalf("全員 %d 人（want 5）", len(all))
	}
	// 学年の値がない人は nil
	for _, p := range all {
		if p.ID == suzuki && p.Grade != nil {
			t.Fatalf("学年の値がないのに nil でない: %+v", p)
		}
	}

	staff, err := s.ExportStaff(ctx, year)
	if err != nil || len(staff) != 1 || staff[0].PersonID != tanaka || staff[0].Department != "総務部" || staff[0].Position != "chair" {
		t.Fatalf("スタッフ: %+v %v", staff, err)
	}

	parts, err := s.ExportParticipations(ctx, year)
	if err != nil || len(parts) != 2 || parts[0].OrganizationName != "2年1組" || parts[1].Kind != domain.KindShop || parts[1].Status != "applied" {
		t.Fatalf("参加: %+v %v", parts, err)
	}

	ms, err := s.ExportMemberships(ctx, year)
	if err != nil || len(ms) != 3 || ms[0].OrganizationName != "2年1組" || ms[0].DisplayName != "山田" {
		t.Fatalf("所属の書き出し: %+v %v", ms, err)
	}

	// 団体ごとの一覧の材料: フィルター
	rows, err := s.YearMemberships(ctx, year, app.PeopleFilter{})
	if err != nil || len(rows) != 3 {
		t.Fatalf("所属（フィルターなし）: %d 件 %v", len(rows), err)
	}
	shop := domain.KindShop
	rows, err = s.YearMemberships(ctx, year, app.PeopleFilter{Kind: &shop})
	if err != nil || len(rows) != 2 {
		t.Fatalf("種類 shop: %d 件 %v", len(rows), err)
	}
	cook := domain.RoleCook
	rows, err = s.YearMemberships(ctx, year, app.PeopleFilter{Role: &cook})
	if err != nil || len(rows) != 1 || rows[0].Person.ID != yamada {
		t.Fatalf("役割 cook: %+v %v", rows, err)
	}
	orgID := orgA
	rows, err = s.YearMemberships(ctx, year, app.PeopleFilter{OrganizationID: &orgID})
	if err != nil || len(rows) != 1 || rows[0].OrganizationName != "2年1組" {
		t.Fatalf("団体 A: %+v %v", rows, err)
	}
	groups := app.GroupPeopleByOrganization(rows)
	if len(groups) != 1 || len(groups[0].Members) != 1 || groups[0].Members[0].Person.Grade == nil {
		t.Fatalf("団体ごと: %+v", groups)
	}

	// 所属のない学生: 所属がなく学生の人（スタッフだけの田中も入る）。教員は入らない
	unaff, err := s.UnaffiliatedStudents(ctx, year)
	if err != nil || len(unaff) != 2 || unaff[0].ID != suzuki || unaff[1].ID != tanaka {
		t.Fatalf("所属のない学生: %+v %v", unaff, err)
	}
	g := app.UnaffiliatedGroup(unaff)
	if g.Organization != nil || len(g.Members) != 2 {
		t.Fatalf("所属のない学生の一組: %+v", g)
	}
}
