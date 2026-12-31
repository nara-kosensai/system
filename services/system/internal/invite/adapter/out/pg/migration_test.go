package pg_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/db"
	"github.com/fumikun/hr/libs/go/platform/testdb"
)

// 00107（招待コード）の up と down。前からいる人のうち、招待URL・参加コード・招待メールを使った人だけに時刻が入り、
// 配った招待URL は使えなくなる。一括削除（10-FR-54）の対象が決まるので、数え間違えると使った人が消える。
func TestMigration00107MarksPastCodeUse(t *testing.T) {
	ctx := context.Background()
	pool := testdb.NewWith(t, nil)
	fsys := testdb.Migrations(t)
	if _, err := db.UpTo(ctx, pool, fsys, 106); err != nil {
		t.Fatalf("up to 106: %v", err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	ids := map[string]uuid.UUID{}
	for _, n := range []string{"admin", "link", "code", "mail", "recovery", "never"} {
		ids[n] = uuid.New()
		exec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, $2, $3, 'student')`, ids[n], n+"@example.test", n)
	}
	link, fy, org, p := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, fy)
	exec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'class')`, org)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', '店')`, p, org, fy)
	exec(`INSERT INTO membership_request (id, participation_id, person_id, requested_at) VALUES ($1, $2, $3, now())`, uuid.New(), p, ids["code"])
	for _, v := range [][2]string{{"mail", "registration"}, {"recovery", "recovery"}} {
		exec(`INSERT INTO invitation (id, email, purpose, affiliation, invited_by, token_hash, expires_at, used_at) VALUES ($1, $2, $3, 'student', $4, $5, now(), now())`,
			uuid.New(), v[0]+"@example.test", v[1], ids["admin"], []byte(v[0]))
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`SELECT set_config('app.worker', 'on', true)`, nil},
		{`INSERT INTO invite_link (id, token_hash, affiliation, created_by, expires_at) VALUES ($1, 'x', 'student', $2, now() + interval '1 day')`, []any{link, ids["admin"]}},
		{`INSERT INTO invite_link_use (link_id, person_id, used_at) VALUES ($1, $2, now())`, []any{link, ids["link"]}},
	} {
		if _, err := tx.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("%s: %v", q.sql, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	if _, err := db.UpTo(ctx, pool, fsys, 107); err != nil {
		t.Fatalf("up 107: %v", err)
	}
	for n, id := range ids {
		var used bool
		if err := pool.QueryRow(ctx, `SELECT invite_code_used_at IS NOT NULL FROM person WHERE id = $1`, id).Scan(&used); err != nil {
			t.Fatal(err)
		}
		if want := n == "link" || n == "code" || n == "mail"; used != want {
			t.Errorf("%s: 使った記録 = %v（期待 %v）", n, used, want)
		}
	}
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.worker', 'on', true)`); err != nil {
		t.Fatal(err)
	}
	var revoked bool
	if err := tx.QueryRow(ctx, `SELECT revoked_at IS NOT NULL FROM invite_link WHERE id = $1`, link).Scan(&revoked); err != nil || !revoked {
		t.Fatalf("以前の招待URL が使える: %v %v", revoked, err)
	}
	_ = tx.Rollback(ctx)

	if _, err := db.DownTo(ctx, pool, fsys, 106); err != nil {
		t.Fatalf("down to 106: %v", err)
	}
	if _, err := db.UpTo(ctx, pool, fsys, 107); err != nil {
		t.Fatalf("second up: %v", err)
	}
}
