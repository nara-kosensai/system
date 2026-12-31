package pg_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/privacy/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/privacy/app"
	"github.com/fumikun/hr/services/system/internal/privacy/domain"
)

// 退会（19-FR-64・匿名化）: 個人の情報とログインを消し、承認の記録は残す。最後の管理者は退会できない。
func TestWithdrawAnonymizes(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	leaver, admin, fy := uuid.New(), uuid.New(), uuid.New()
	_, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation, is_admin) VALUES
($1, 'leaver@example.test', '退会する人', 'student', false), ($2, 'admin@example.test', '管理者', 'teacher', true)`, leaver, admin)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, fy)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO person_term (person_id, fiscal_year_id, grade, class_name) VALUES ($1, $2, 2, 'A')`, leaver, fy)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO inbox_item (id, person_id, kind, title, body, priority, source, created_at) VALUES (gen_random_uuid(), $1, 'notice', 't', 'b', 0, 'x', now())`, leaver)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO mcp_upload_token (token_hash, person_id, fiscal_year_id, receipt_id, expires_at, created_at) VALUES
('\x01', $1, $3, gen_random_uuid(), now() + interval '10 minutes', now()), ('\x02', $2, $3, gen_random_uuid(), now() + interval '10 minutes', now())`, leaver, admin, fy)
	must(err)

	w := &app.Withdrawals{Store: pg.NewWithdrawStore(tx.NewRunner(pool)), Now: time.Now}
	must(w.Withdraw(ctx, leaver))

	var email, name, status string
	var isAdmin bool
	must(pool.QueryRow(ctx, `SELECT email, display_name, status, is_admin FROM person WHERE id = $1`, leaver).Scan(&email, &name, &status, &isAdmin))
	if email == "leaver@example.test" || name == "退会する人" || status != "dormant" || isAdmin {
		t.Fatalf("person not anonymized: %s %s %s %v", email, name, status, isAdmin)
	}
	var n int
	must(pool.QueryRow(ctx, `SELECT count(*) FROM person_term WHERE person_id = $1`, leaver).Scan(&n))
	if n != 0 {
		t.Fatalf("person_term rows kept: %d", n)
	}
	must(pool.QueryRow(ctx, `SELECT count(*) FROM inbox_item WHERE person_id = $1`, leaver).Scan(&n))
	if n != 0 {
		t.Fatalf("inbox rows kept: %d", n)
	}
	// 領収書の PDF の送り先は、退会した人の分だけ消える
	var others int
	must(pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE person_id = $1), count(*) FILTER (WHERE person_id = $2) FROM mcp_upload_token`, leaver, admin).Scan(&n, &others))
	if n != 0 || others != 1 {
		t.Fatalf("mcp_upload_token rows: leaver %d, others %d", n, others)
	}

	// 最後の管理者は退会できない
	w2 := &app.Withdrawals{Store: pg.NewWithdrawStore(tx.NewRunner(pool)), Now: time.Now}
	if err := w2.Withdraw(ctx, admin); !errors.Is(err, domain.ErrLastAdmin) {
		t.Fatalf("last admin withdraw: %v", err)
	}
}

// 団体の代表者は、ほかに代表者がいても退会できない（代表者を変えられるのは管理者だけ。10-FR-53）。
func TestRepresentativeCannotWithdraw(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	a, b, fy, org, p := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'a@example.test', 'A', 'student'), ($2, 'b@example.test', 'B', 'student')`, a, b)
	exec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, fy)
	exec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'class')`, org)
	exec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', '店')`, p, org, fy)
	exec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES (gen_random_uuid(), $1, $2, 'representative'), (gen_random_uuid(), $1, $3, 'member')`, p, a, b)
	w := &app.Withdrawals{Store: pg.NewWithdrawStore(tx.NewRunner(pool)), Now: time.Now}
	if err := w.Withdraw(ctx, a); !errors.Is(err, domain.ErrRepresentative) {
		t.Fatalf("ただ一人の代表者の退会: %v", err)
	}
	exec(`UPDATE membership SET role = 'representative' WHERE person_id = $1`, b)
	if err := w.Withdraw(ctx, a); !errors.Is(err, domain.ErrRepresentative) {
		t.Fatalf("ほかに代表者のいる代表者の退会: %v", err)
	}
	// 管理者が役割を変えれば退会できる
	exec(`UPDATE membership SET role = 'member' WHERE person_id = $1`, a)
	if err := w.Withdraw(ctx, a); err != nil {
		t.Fatalf("代表者でなくなった人の退会: %v", err)
	}
	// 終わった参加の代表者は退会できる
	exec(`UPDATE participation SET status = 'settled' WHERE id = $1`, p)
	if err := w.Withdraw(ctx, b); err != nil {
		t.Fatalf("終わった参加の代表者の退会: %v", err)
	}
}
