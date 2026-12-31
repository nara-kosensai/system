package pg_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/directory/adapter/out/pg"
)

func TestYearParticipations(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	y1, y2, org, dept, person := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	shop, exhibit := uuid.New(), uuid.New()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回'), ($2, 2, '第2回')`, y1, y2)
	exec(`INSERT INTO organization (id, name, kind) VALUES ($1, '3年1組', 'class'), ($2, '写真部', 'club')`, org, uuid.New())
	exec(`INSERT INTO department (id, name) VALUES ($1, '模擬店部')`, dept)
	exec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'a@example.com', '構成員', 'student')`, person)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, status, status_reason, location, owner_department_id)
VALUES ($1, $2, $3, 'shop', '焼きそば', 'suspended', '衛生の指摘', '中庭', $4)`, shop, org, y2, dept)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'exhibit', '展示')`, exhibit, org, y2)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', '前の年度の店')`, uuid.New(), org, y1)
	// 役割を兼ねる人は1人と数える
	exec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $3, $4, 'representative'), ($2, $3, $4, 'seller')`,
		uuid.New(), uuid.New(), shop, person)
	exec(`INSERT INTO participation_advisor (participation_id, person_id, fiscal_year_id) VALUES ($1, $2, $3)`, shop, person, y2)

	list, err := s.YearParticipations(ctx, y2)
	if err != nil || len(list) != 2 {
		t.Fatalf("年度の参加だけを返すこと: %+v %v", list, err)
	}
	if e := list[0]; e.ID != exhibit || e.OwnerDepartmentID != nil || e.OwnerDepartmentName != "" || e.MemberCount != 0 {
		t.Fatalf("未設定の項目は空: %+v", e)
	}
	if p := list[1]; p.ID != shop || p.OrganizationName != "3年1組" || p.OwnerDepartmentName != "模擬店部" || p.StatusReason != "衛生の指摘" ||
		p.Location != "中庭" || p.MemberCount != 1 || p.AdvisorCount != 1 || p.Version != 1 {
		t.Fatalf("一覧の項目: %+v", p)
	}

	orgs, err := s.Organizations(ctx)
	if err != nil || len(orgs) != 2 || orgs[0].Name != "3年1組" || orgs[0].Kind != "class" {
		t.Fatalf("団体の一覧: %+v %v", orgs, err)
	}
}
