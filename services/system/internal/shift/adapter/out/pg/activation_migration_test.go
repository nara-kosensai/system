package pg_test

import (
	"context"
	"testing"
	"time"

	"github.com/fumikun/hr/libs/go/platform/db"
	"github.com/fumikun/hr/libs/go/platform/testdb"
)

// 00109 は、部門の有効化を各メンバーの個人の設定に移す。ログインできる人・できない人が変わらないことを確かめる。
func TestMigration00109MovesDepartmentActivation(t *testing.T) {
	ctx := context.Background()
	pool := testdb.NewWith(t, nil)
	fsys := testdb.Migrations(t)
	if _, err := db.UpTo(ctx, pool, fsys, 108); err != nil {
		t.Fatalf("up to 108: %v", err)
	}
	for _, q := range []string{
		`INSERT INTO departments (id, name, activated_at) VALUES (9101, '有効', '2026-01-01Z'), (9102, '予約', '2099-01-01Z'), (9103, '無効', NULL)`,
		`INSERT INTO users (id, email, name, activated_at) VALUES (9201, 'a@example.test', 'a', NULL), (9202, 'b@example.test', 'b', '2025-01-01Z'),
			(9203, 'c@example.test', 'c', NULL), (9204, 'd@example.test', 'd', NULL), (9205, 'e@example.test', 'e', '2098-01-01Z')`,
		`INSERT INTO user_roles (user_id, department_id) VALUES (9201, 9101), (9201, 9102), (9202, 9101), (9203, 9102), (9204, 9103), (9205, 9101)`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if _, err := db.UpTo(ctx, pool, fsys, 109); err != nil {
		t.Fatalf("up to 109: %v", err)
	}
	for id, want := range map[int]string{9201: "2026-01-01", 9202: "2025-01-01", 9203: "2099-01-01", 9204: "", 9205: "2026-01-01"} {
		var user, person *time.Time
		if err := pool.QueryRow(ctx, `SELECT u.activated_at, p.activated_at FROM users u JOIN person p ON p.legacy_id = u.id WHERE u.id = $1`, id).Scan(&user, &person); err != nil {
			t.Fatal(err)
		}
		for what, at := range map[string]*time.Time{"users": user, "person": person} {
			got := ""
			if at != nil {
				got = at.UTC().Format("2006-01-02")
			}
			if got != want {
				t.Errorf("%d %s = %q, want %q", id, what, got, want)
			}
		}
	}
	var left int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM departments WHERE activated_at IS NOT NULL`).Scan(&left); err != nil || left != 0 {
		t.Errorf("departments left = %d %v", left, err)
	}
}
