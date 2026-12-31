package pg_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/accounts/db/migrations"
	idpg "github.com/fumikun/hr/services/accounts/internal/identity/adapter/out/pg"
)

// 年度末の休眠の対象（03-FR-72）の選び方を確かめる: 有効・管理者でない・KOS が残すと言っていない・招待を待っていない人。
func TestDormancyTargetSelection(t *testing.T) {
	pool := testdb.NewWith(t, migrations.FS)
	ctx := tx.WithSystem(t.Context())
	r := tx.NewRunner(pool)
	st := idpg.NewStore(r)
	now := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	active, admin, suspended, retained, pending := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for id, email := range map[uuid.UUID]string{active: "a@example.test", admin: "adm@example.test", suspended: "s@example.test", retained: "r@example.test", pending: "p@example.test"} {
		exec(`INSERT INTO account (id, email, display_name, status, is_admin, activated_at) VALUES ($1, $2, '人', 'active', $3, $4)`,
			id, email, id == admin, now.Add(-time.Hour))
	}
	exec(`UPDATE account SET status = 'suspended' WHERE id = $1`, suspended)
	exec(`INSERT INTO invitation (id, email, purpose, invited_by, token_hash, expires_at) VALUES ($1, 'p@example.test', 'recovery', $2, $3, $4)`,
		uuid.New(), admin, []byte("h-pending"), now.Add(time.Hour))

	// KOS の一覧（retained だけ）を置く。一覧の置き換えは全体で、前の一覧の人は残らない
	if _, ok, err := st.RetainedGeneratedAt(ctx); err != nil || ok {
		t.Fatalf("一覧がまだないはず: %v %v", ok, err)
	}
	if err := st.ReplaceRetained(ctx, []uuid.UUID{suspended}, now, now); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceRetained(ctx, []uuid.UUID{retained}, now, now); err != nil {
		t.Fatal(err)
	}
	if at, ok, err := st.RetainedGeneratedAt(ctx); err != nil || !ok || !at.Equal(now) {
		t.Fatalf("一覧の時刻: %v %v %v", at, ok, err)
	}

	got, err := st.DormancyTargets(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].PersonID != active {
		t.Fatalf("対象は有効で残さない人だけのはず: %+v", got)
	}

	ids, err := st.MarkDormant(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != active {
		t.Fatalf("休眠にした人: %v", ids)
	}
	// 前の一覧にいた人（suspended）は、一覧から外れたので残った。置き換えの後の一覧だけが効く
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM retained_person`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("一覧の件数は1のはず: %d %v", n, err)
	}
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM account WHERE id = $1`, retained).Scan(&status); err != nil || status != "active" {
		t.Fatalf("残す人の状態が変わった: %q %v", status, err)
	}
}
