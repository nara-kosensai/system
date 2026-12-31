package pg_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	idpg "github.com/fumikun/hr/services/system/internal/identity/adapter/out/pg"
)

// 年度末の休眠の対象（03-FR-72）の選び方を確かめる。
func TestDormancyTargetSelection(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	s := idpg.NewStore(tx.NewRunner(pool))
	now := time.Now()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// 次の年度（対象の判定の年度）と、前の年度（所属があっても、次の年度の判定には効かない）
	next, prev := uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 2, '次'), ($2, 1, '前')`, next, prev)
	org, part := uuid.New(), uuid.New()
	exec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'class')`, org)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'exhibit', '企画')`, part, org, next)
	prevPart := uuid.New()
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'exhibit', '前の企画')`, prevPart, org, prev)
	dep := uuid.New()
	exec(`INSERT INTO department (id, name) VALUES ($1, '総務')`, dep)

	person := func(email, aff, status string, admin bool) uuid.UUID {
		t.Helper()
		id := uuid.New()
		exec(`INSERT INTO person (id, email, display_name, affiliation, status, is_admin) VALUES ($1, $2, $3, $4, $5, $6)`,
			id, email, "名前 "+email, aff, status, admin)
		return id
	}
	admin := person("admin@example.test", "teacher", "active", true)
	stud := person("stud@example.test", "student", "active", false)
	ext := person("ext@example.test", "external", "active", false)
	teach := person("teach@example.test", "teacher", "active", false)
	adm := person("adm@example.test", "student", "active", true)
	inMember := person("member@example.test", "student", "active", false)
	inStaff := person("staff@example.test", "student", "active", false)
	invited := person("invited@example.test", "student", "active", false)
	expired := person("expired@example.test", "student", "active", false)
	suspended := person("suspended@example.test", "student", "suspended", false)
	prevOnly := person("prev@example.test", "student", "active", false)

	exec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'member')`, uuid.New(), part, inMember)
	exec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'member')`, uuid.New(), prevPart, prevOnly)
	exec(`INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position) VALUES ($1, $2, $3, $4, 'member')`, uuid.New(), inStaff, next, dep)

	want := map[uuid.UUID]bool{stud: true, ext: true, prevOnly: true, expired: true, invited: true} // 招待の除外は廃止（人ごとの招待はない）。invited も対象
	got, err := s.DormancyTargets(ctx, next, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("対象の数: %d（want %d）: %+v", len(got), len(want), got)
	}
	for _, g := range got {
		if !want[g.PersonID] {
			t.Errorf("対象に入るべきでない人: %s（%s）", g.PersonID, g.DisplayName)
		}
	}
	// 除外された人は、どれも対象に入らない（teach・adm・inMember・inStaff・suspended・admin）
	for _, id := range []uuid.UUID{teach, adm, inMember, inStaff, suspended, admin} {
		for _, g := range got {
			if g.PersonID == id {
				t.Errorf("除外されるべき人が対象に入った: %s", id)
			}
		}
	}

	// 年度が無いときは ErrNotFound
	if _, err := s.DormancyTargets(ctx, uuid.New(), now); err == nil {
		t.Fatal("存在しない年度で対象が返った")
	}

	// 残す一覧（RetainedPersons）は、対象の補集合（人の全部から対象を引いたもの）
	retained, err := s.RetainedPersons(ctx, next, now)
	if err != nil {
		t.Fatal(err)
	}
	all := []uuid.UUID{admin, stud, ext, teach, adm, inMember, inStaff, invited, expired, suspended, prevOnly}
	if len(retained) != len(all)-len(want) {
		t.Fatalf("残す人の数: %d（want %d）", len(retained), len(all)-len(want))
	}
	inRetained := map[uuid.UUID]bool{}
	for _, id := range retained {
		inRetained[id] = true
	}
	for _, id := range all {
		if inRetained[id] == want[id] {
			t.Errorf("補集合になっていない: %s（対象 %v・残す %v）", id, want[id], inRetained[id])
		}
	}

	// 次の年度は、作成中（prep）の年度のうち番号の小さいもの。両方 prep なら前の年度（番号 1）が先
	if id, num, err := s.NextPreparingFiscalYear(ctx); err != nil || id != prev || num != 1 {
		t.Fatalf("次の年度: %v %d %v", id, num, err)
	}
	exec(`UPDATE fiscal_year SET status = 'closed' WHERE id = $1`, prev)
	if id, num, err := s.NextPreparingFiscalYear(ctx); err != nil || id != next || num != 2 {
		t.Fatalf("前の年度を閉じた後の次の年度: %v %v", id, err)
	}
	exec(`UPDATE fiscal_year SET status = 'session' WHERE id = $1`, next)
	if _, _, err := s.NextPreparingFiscalYear(ctx); err == nil {
		t.Fatal("作成中の年度がないのに見つかった")
	}
}
