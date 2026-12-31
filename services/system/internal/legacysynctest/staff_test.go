package legacysynctest_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/testdb"
)

type staffFix struct {
	t    *testing.T
	pool *pgxpool.Pool
}

func (f staffFix) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(context.Background(), sql, args...); err != nil {
		f.t.Fatalf("%s: %v", sql, err)
	}
}

func (f staffFix) year(number int, status string, current bool) uuid.UUID {
	f.t.Helper()
	id := uuid.New()
	f.exec(`INSERT INTO fiscal_year (id, number, name, status, is_current) VALUES ($1, $2, 'Y' || $2::int, $3, $4)`, id, number, status, current)
	return id
}

func (f staffFix) switchTo(id uuid.UUID) {
	f.t.Helper()
	f.exec(`UPDATE fiscal_year SET is_current = false WHERE is_current`)
	f.exec(`UPDATE fiscal_year SET is_current = true WHERE id = $1`, id)
}

// position は、年度の所属の役職（なければ空）
func (f staffFix) position(year uuid.UUID, email, dept string) string {
	f.t.Helper()
	var pos string
	err := f.pool.QueryRow(context.Background(), `SELECT COALESCE((SELECT sa.position FROM staff_assignment sa
JOIN person p ON p.id = sa.person_id JOIN department d ON d.id = sa.department_id
WHERE sa.fiscal_year_id = $1 AND p.email = $2 AND d.name = $3), '')`, year, email, dept).Scan(&pos)
	if err != nil {
		f.t.Fatal(err)
	}
	return pos
}

func (f staffFix) want(year uuid.UUID, email, dept, pos string) {
	f.t.Helper()
	if got := f.position(year, email, dept); got != pos {
		f.t.Errorf("%s / %s = %q, want %q", email, dept, got, pos)
	}
}

func (f staffFix) count(sql string, args ...any) (n int) {
	f.t.Helper()
	if err := f.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func newStaffFix(t *testing.T) staffFix {
	f := staffFix{t: t, pool: testdb.New(t, true)}
	f.exec(`INSERT INTO users (id, email, name) VALUES (1, 'a@example.test', 'A'), (2, 'b@example.test', 'B')`)
	f.exec(`INSERT INTO departments (id, name) VALUES (1, '総務部'), (2, '模擬店部')`)
	f.exec(`INSERT INTO department_units (id, department_id, name) VALUES (1, 2, '食品課')`)
	return f
}

// 旧の所属への書き込みが、今の年度の所属に写る（10-FR-03）
func TestUserRolesSyncToCurrentYear(t *testing.T) {
	f := newStaffFix(t)
	f.exec(`INSERT INTO user_roles (user_id, department_id, kind) VALUES (1, 1, 'manager')`) // 年度がなくても失敗しない
	year := f.year(61, "prep", true)
	f.want(year, "a@example.test", "総務部", "head") // 年度ができたときに写る

	f.exec(`INSERT INTO user_roles (user_id, department_id, kind, unit_id) VALUES (2, 2, 'manager', 1)`)
	f.want(year, "b@example.test", "模擬店部", "section_head")
	f.exec(`UPDATE user_roles SET kind = 'general' WHERE user_id = 2`)
	f.want(year, "b@example.test", "模擬店部", "member")
	f.exec(`UPDATE user_roles SET department_id = 1, unit_id = NULL WHERE user_id = 2`)
	f.want(year, "b@example.test", "模擬店部", "")
	f.want(year, "b@example.test", "総務部", "member")
	f.exec(`DELETE FROM users WHERE id = 2`)
	f.want(year, "b@example.test", "総務部", "")

	// 1つの取引で入れ直しても、利用の許可の計算し直しは人ごとに1回
	f.exec(`UPDATE outbox_events SET dispatched_at = now()`)
	f.exec(`DO $$ BEGIN
  DELETE FROM user_roles WHERE user_id = 1;
  INSERT INTO user_roles (user_id, department_id, kind) VALUES (1, 1, 'general'), (1, 2, 'general');
END $$`)
	f.want(year, "a@example.test", "総務部", "member")
	f.want(year, "a@example.test", "模擬店部", "member")
	if n := f.count(`SELECT count(*) FROM outbox_events WHERE topic = 'buddycom.entitlements.changed' AND dispatched_at IS NULL`); n != 1 {
		t.Errorf("events = %d, want 1", n)
	}
}

// 年度を切り替えると、新しい年度に今の所属が入り、前の年度の所属は残る
func TestStaffFollowsCurrentYear(t *testing.T) {
	f := newStaffFix(t)
	old := f.year(61, "prep", true)
	f.exec(`INSERT INTO user_roles (user_id, department_id) VALUES (1, 1), (2, 2)`)
	next := f.year(62, "prep", false)
	// 旧と結び付かない部門の所属（API で作ったもの）は、写しで消えない
	own := uuid.New()
	f.exec(`INSERT INTO department (id, name) VALUES ($1, '顧問')`, own)
	f.exec(`INSERT INTO staff_assignment (id, person_id, fiscal_year_id, department_id, position)
SELECT gen_random_uuid(), id, $1, $2, 'member' FROM person WHERE email = 'a@example.test'`, next, own)

	f.switchTo(next)
	f.want(next, "a@example.test", "総務部", "member")
	f.want(next, "a@example.test", "顧問", "member")
	f.exec(`DELETE FROM user_roles WHERE user_id = 2`)
	f.want(next, "b@example.test", "模擬店部", "")
	f.want(old, "b@example.test", "模擬店部", "member")

	// 終わった年度に戻しても、その年度の記録は変わらない
	f.exec(`UPDATE fiscal_year SET status = 'closed' WHERE id = $1`, old)
	f.switchTo(old)
	f.want(old, "b@example.test", "模擬店部", "member")
}

// 旧の部門の追加・改名・削除が、新しい部門に写る（10-FR-02）
func TestDepartmentsSync(t *testing.T) {
	f := newStaffFix(t)
	year := f.year(61, "prep", true)
	active := func(name string) int {
		return f.count(`SELECT count(*) FROM department d JOIN department_edition e ON e.department_id = d.id
WHERE d.name = $1 AND e.fiscal_year_id = $2 AND e.active`, name, year)
	}
	if active("総務部") != 1 {
		t.Error("既存の部門が、年度ができたときに有効にならない")
	}
	// 同じ名前の部が新しい台帳にあれば、増やさずに結び付ける
	f.exec(`INSERT INTO department (id, name) VALUES (gen_random_uuid(), '企画部')`)
	f.exec(`INSERT INTO departments (id, name) VALUES (3, '企画部')`)
	if n := f.count(`SELECT count(*) FROM department WHERE name = '企画部'`); n != 1 || active("企画部") != 1 {
		t.Errorf("企画部 = %d 件, active = %d", n, active("企画部"))
	}
	f.exec(`UPDATE departments SET name = '企画広報部' WHERE id = 3`)
	if active("企画広報部") != 1 {
		t.Error("改名が写らない")
	}
	f.exec(`DELETE FROM departments WHERE id = 3`)
	if n := f.count(`SELECT count(*) FROM department WHERE name = '企画広報部'`); n != 1 || active("企画広報部") != 0 {
		t.Errorf("削除のあと = %d 件, active = %d（残して無効にする）", n, active("企画広報部"))
	}
}
