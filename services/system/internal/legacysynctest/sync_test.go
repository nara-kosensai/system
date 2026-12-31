// Package legacysynctest は、旧 Hono の users・user_identities への書き込みが、Kosensai ID の分離
// （00081・00083）のあとも失敗しないことを確かめる。
package legacysynctest_test

import (
	"context"
	"testing"

	"github.com/fumikun/hr/libs/go/platform/testdb"
)

func TestLegacyWritesSurviveSplit(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	var uid int32
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, name, is_admin) VALUES ('a@example.test', 'A', true) RETURNING id`).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	// Microsoft の結び付け・外し（旧 Hono）
	exec(`INSERT INTO user_identities (user_id, tid, oid) VALUES ($1, 'tid', 'oid')`, uid)
	exec(`DELETE FROM user_identities WHERE user_id = $1`, uid)
	// メールの変更と、管理者でなくすこと（person へ写る）
	exec(`UPDATE users SET email = 'b@example.test', is_admin = false WHERE id = $1`, uid)
	var email string
	var admin bool
	if err := pool.QueryRow(ctx, `SELECT email, is_admin FROM person WHERE legacy_id = $1`, uid).Scan(&email, &admin); err != nil {
		t.Fatal(err)
	}
	if email != "b@example.test" || admin {
		t.Fatalf("person = %q admin=%v", email, admin)
	}
}
