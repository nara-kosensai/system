package pg_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/fumikun/hr/libs/go/platform/db"
	"github.com/fumikun/hr/libs/go/platform/testdb"
)

// 00094（年度を外す）の up と down。00093 の形で、年度ごとの行を入れてから動かす。
// up は組・人ごとにいちばん新しい更新を残す。down は今の年度へ戻す（2026-12-22 の決定）。
func TestMigration00094UpCollapsesAndDownRestores(t *testing.T) {
	ctx := context.Background()
	pool := testdb.NewWith(t, nil)
	fsys := testdb.Migrations(t)
	if _, err := db.UpTo(ctx, pool, fsys, 93); err != nil {
		t.Fatalf("up to 93: %v", err)
	}
	seed(t, ctx, pool)

	if _, err := db.Up(ctx, pool, fsys); err != nil {
		t.Fatalf("up 94: %v", err)
	}
	// 契約の総数は一行（いちばん新しい 50）
	assertInt(t, ctx, pool, `SELECT count(*)::int FROM license_plan`, 1)
	assertInt(t, ctx, pool, `SELECT total FROM license_plan`, 50)
	// 配分は組ごと（執行部はいちばん新しい 7、放送部は 3）
	assertInt(t, ctx, pool, `SELECT allocated FROM license_allocation WHERE group_code = 'executive'`, 7)
	assertInt(t, ctx, pool, `SELECT count(*)::int FROM license_allocation`, 2)
	// 名簿は人・組ごとに一行（役職はいちばん新しい「会長」）
	assertString(t, ctx, pool, `SELECT title FROM license_group_member WHERE group_code = 'executive' AND person_id = $1`, "会長", seedA)
	assertInt(t, ctx, pool, `SELECT count(*)::int FROM license_group_member`, 2)
	// 組の管理者は人・組ごとに一行
	assertInt(t, ctx, pool, `SELECT count(*)::int FROM license_group_admin`, 1)
	// 招待のリンクの年度の列は消えている
	assertInt(t, ctx, pool, `SELECT count(*)::int FROM information_schema.columns WHERE table_name = 'invite_link' AND column_name = 'license_fiscal_year_id'`, 0)

	if _, err := db.DownTo(ctx, pool, fsys, 93); err != nil {
		t.Fatalf("down to 93: %v", err)
	}
	// 戻した年度は今の年度（cur）
	assertInt(t, ctx, pool, `SELECT count(*)::int FROM license_plan p JOIN fiscal_year f ON f.id = p.fiscal_year_id AND f.is_current`, 1)
	assertInt(t, ctx, pool, `SELECT count(*)::int FROM license_allocation a JOIN fiscal_year f ON f.id = a.fiscal_year_id AND f.is_current`, 2)
	assertInt(t, ctx, pool, `SELECT count(*)::int FROM license_group_member m JOIN fiscal_year f ON f.id = m.fiscal_year_id AND f.is_current`, 2)
	assertInt(t, ctx, pool, `SELECT count(*)::int FROM license_group_admin a JOIN fiscal_year f ON f.id = a.fiscal_year_id AND f.is_current`, 1)
	assertInt(t, ctx, pool, `SELECT count(*)::int FROM invite_link l JOIN fiscal_year f ON f.id = l.license_fiscal_year_id AND f.is_current WHERE l.license_group = 'executive'`, 1)

	// もう一度 up できる（down と up の往復）
	if _, err := db.Up(ctx, pool, fsys); err != nil {
		t.Fatalf("second up: %v", err)
	}
	assertInt(t, ctx, pool, `SELECT total FROM license_plan`, 50)
}

// 00112 は、執行部・放送部の所属があって利用者の行がない人に、利用者の行を作る。ログインは有効にしない。
func TestMigration00112CreatesUsersForMembers(t *testing.T) {
	ctx := context.Background()
	pool := testdb.NewWith(t, nil)
	fsys := testdb.Migrations(t)
	if _, err := db.UpTo(ctx, pool, fsys, 111); err != nil {
		t.Fatalf("up to 111: %v", err)
	}
	mustExec(t, ctx, pool, `INSERT INTO person (id, email, display_name, affiliation) VALUES
($1, 'member@example.test', '所属あり', 'student'), (gen_random_uuid(), 'outsider@example.test', '所属なし', 'student')`, seedA)
	mustExec(t, ctx, pool, `INSERT INTO license_group_member (group_code, person_id, title) VALUES ('executive', $1, '会長'), ('broadcast', $1, '一般')`, seedA)

	if _, err := db.Up(ctx, pool, fsys); err != nil {
		t.Fatalf("up: %v", err)
	}
	assertInt(t, ctx, pool, `SELECT count(*)::int FROM users`, 1)
	assertInt(t, ctx, pool, `SELECT count(*)::int FROM users u JOIN person p ON p.legacy_id = u.id
WHERE p.email = 'member@example.test' AND u.name = '所属あり' AND u.activated_at IS NULL AND NOT u.is_admin`, 1)
	assertInt(t, ctx, pool, `SELECT count(*)::int FROM license_group_member`, 2)
}

var seedA = uuid.MustParse("00000000-0000-4000-8000-00000000000a")

// seed は 00093 の形で、年度ごとの行を入れる（古い年度と今の年度）。
func seed(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	fyOld, fyCur := uuid.New(), uuid.New()
	pB := uuid.New()
	mustExec(t, ctx, pool, `INSERT INTO fiscal_year (id, number, name, is_current) VALUES ($1, 1, '第1回', false), ($2, 2, '第2回', true)`, fyOld, fyCur)
	mustExec(t, ctx, pool, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'a@example.test', '甲', 'student'), ($2, 'b@example.test', '乙', 'student')`, seedA, pB)
	jan, jun := "2026-01-01T00:00:00Z", "2026-06-01T00:00:00Z"
	mustExec(t, ctx, pool, `INSERT INTO license_plan (fiscal_year_id, total, updated_by, updated_at) VALUES ($1, 10, $3, $4), ($2, 50, $3, $5)`, fyOld, fyCur, seedA, jan, jun)
	mustExec(t, ctx, pool, `INSERT INTO license_allocation (fiscal_year_id, group_code, allocated, updated_by, updated_at) VALUES
	  ($1, 'executive', 5, $3, $4), ($2, 'executive', 7, $3, $5), ($2, 'broadcast', 3, $3, $5)`, fyOld, fyCur, seedA, jan, jun)
	mustExec(t, ctx, pool, `INSERT INTO license_group_member (group_code, fiscal_year_id, person_id, title, created_at, updated_at) VALUES
	  ('executive', $1, $3, '書記', $5, $5), ('executive', $2, $3, '会長', $6, $6), ('broadcast', $2, $4, '部員', $6, $6)`,
		fyOld, fyCur, seedA, pB, jan, jun)
	mustExec(t, ctx, pool, `INSERT INTO license_group_admin (group_code, fiscal_year_id, person_id, granted_by, created_at) VALUES
	  ('executive', $1, $2, $2, $3), ('executive', $4, $2, $2, $5)`, fyOld, seedA, jan, fyCur, jun)
	mustExec(t, ctx, pool, `INSERT INTO invite_link (id, token_hash, affiliation, created_by, expires_at, license_group, license_fiscal_year_id, license_title)
	  VALUES ($1, $2, 'student', $3, now() + interval '7 days', 'executive', $4, '副会長')`,
		uuid.New(), []byte("0123456789abcdef0123456789abcdef"), seedA, fyCur)
}

func mustExec(t *testing.T, ctx context.Context, pool *pgxpool.Pool, q string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(ctx, q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func assertInt(t *testing.T, ctx context.Context, pool *pgxpool.Pool, q string, want int) {
	t.Helper()
	var got int
	if err := pool.QueryRow(ctx, q).Scan(&got); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	if got != want {
		t.Fatalf("%s = %d, want %d", q, got, want)
	}
}

func assertString(t *testing.T, ctx context.Context, pool *pgxpool.Pool, q, want string, args ...any) {
	t.Helper()
	var got string
	if err := pool.QueryRow(ctx, q, args...).Scan(&got); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	if got != want {
		t.Fatalf("%s = %q, want %q", q, got, want)
	}
}
