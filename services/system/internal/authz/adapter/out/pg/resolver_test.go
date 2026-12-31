package pg_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/authz"
	"github.com/fumikun/hr/services/system/internal/authz/adapter/out/pg"
)

// 参加に対する、人ごとの関係を一つずつ確かめる（SPEC-09 §3）
func TestParticipationRelations(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t, true)
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	fy, fyPast, org, part := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	dOwner, dOther := uuid.New(), uuid.New()
	// 当年度は fy。fyPast は終わった年度（staff の判定に数えない）
	mustExec(`INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 1, '第1回', true)`, fy)
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 0, '第0回')`, fyPast)
	mustExec(`INSERT INTO department (id, name) VALUES ($1, '所管部'), ($2, '別の部')`, dOwner, dOther)
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'club')`, org)
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, owner_department_id)
	  VALUES ($1, $2, $3, 'exhibit', '企画', $4)`, part, org, fy, dOwner)

	// 人を作る
	people := map[string]uuid.UUID{}
	for i, name := range []string{"rep", "rep2", "member", "advisor", "officer", "owner_staff", "other_staff", "outsider", "nobody", "owner_lead", "past_staff"} {
		id := uuid.New()
		people[name] = id
		mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, $2, $3, 'student')`,
			id, name+string(rune('a'+i))+"@example.test", name)
	}
	mustExec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES
	  ($1, $2, $3, 'representative'), ($4, $2, $5, 'representative'), ($6, $2, $7, 'member')`,
		uuid.New(), part, people["rep"], uuid.New(), people["rep2"], uuid.New(), people["member"])
	mustExec(`INSERT INTO participation_advisor (participation_id, person_id, fiscal_year_id) VALUES ($1, $2, $3)`,
		part, people["advisor"], fy)
	mustExec(`INSERT INTO role_assignment (fiscal_year_id, role, person_id) VALUES ($1, 'officer', $2)`, fy, people["officer"])
	mustExec(`INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position) VALUES
	  ($1, $2, $3, $4, 'member'), ($5, $6, $3, $7, 'member'), ($8, $9, $3, $4, 'section_head'),
	  ($10, $11, $12, $4, 'member')`,
		uuid.New(), people["owner_staff"], fy, dOwner, uuid.New(), people["other_staff"], dOther,
		uuid.New(), people["owner_lead"], uuid.New(), people["past_staff"], fyPast)

	r := pg.NewResolver(tx.NewRunner(pool))
	cases := []struct {
		who     string
		isAdmin bool
		want    []authz.Rel
	}{
		{"rep", false, []authz.Rel{authz.RelOrgMember, authz.RelOrgRep}},
		{"rep2", false, []authz.Rel{authz.RelOrgMember, authz.RelOrgRep}},
		{"member", false, []authz.Rel{authz.RelOrgMember}},
		{"advisor", false, []authz.Rel{authz.RelAdvisor}},
		{"officer", false, []authz.Rel{authz.RelSchoolOfficer}},
		{"owner_staff", false, []authz.Rel{authz.RelStaff, authz.RelOwnerDept}},
		{"other_staff", false, []authz.Rel{authz.RelStaff}},
		{"outsider", false, nil},
		{"nobody", true, []authz.Rel{authz.RelAdmin}},
		// 所管部門の課長も、所管部門のスタッフ（dept_member）として数える
		{"owner_lead", false, []authz.Rel{authz.RelStaff, authz.RelOwnerDept}},
		// 終わった年度だけのスタッフは数えない
		{"past_staff", false, nil},
	}
	for _, c := range cases {
		got, err := r.Resolve(ctx, people[c.who], authz.Resource{Kind: authz.KindParticipation, ID: part}, c.isAdmin)
		if err != nil {
			t.Fatalf("%s: %v", c.who, err)
		}
		want := authz.Relations{}
		for _, rel := range c.want {
			want[rel] = true
		}
		if len(got) != len(want) {
			t.Errorf("%s: got %v, want %v", c.who, got, want)
			continue
		}
		for rel := range want {
			if !got[rel] {
				t.Errorf("%s: missing %s (got %v)", c.who, rel, got)
			}
		}
	}

	// 参加がなければ、管理者でも空の関係（存在を隠す）
	got, err := r.Resolve(ctx, people["nobody"], authz.Resource{Kind: authz.KindParticipation, ID: uuid.New()}, true)
	if err != nil || len(got) != 0 {
		t.Fatalf("missing participation: %v %v", got, err)
	}
}
