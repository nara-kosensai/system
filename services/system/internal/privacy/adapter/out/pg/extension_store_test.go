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

// 保存期限の延長（19-FR-62）: 理由と、今より後の日付が要る。申請した人は自分では承認できず、承認で初めて期限が延びる。
func TestRetentionExtensionApproval(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	jst := time.FixedZone("JST", 9*3600)
	now := time.Date(2027, 1, 10, 9, 0, 0, 0, jst)
	a1, a2, fy := uuid.New(), uuid.New(), uuid.New()
	_, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation, is_admin) VALUES
($1, 'a1@example.test', 'A1', 'teacher', true), ($2, 'a2@example.test', 'A2', 'teacher', true)`, a1, a2)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name, retain_until) VALUES ($1, 1, '第1回', '2027-03-31')`, fy)
	must(err)

	x := &app.Extensions{Store: pg.NewExtensionStore(tx.NewRunner(pool)), Now: func() time.Time { return now }}
	until := time.Date(2027, 6, 30, 0, 0, 0, 0, jst)

	// 理由が空・期限が今より前は、申請できない
	if _, err := x.Request(ctx, a1, fy, until, ""); !errors.Is(err, domain.ErrInvalidExtension) {
		t.Fatalf("empty reason: %v", err)
	}
	if _, err := x.Request(ctx, a1, fy, time.Date(2027, 2, 1, 0, 0, 0, 0, jst), "理由"); !errors.Is(err, domain.ErrInvalidExtension) {
		t.Fatalf("earlier date: %v", err)
	}

	e, err := x.Request(ctx, a1, fy, until, "提出の確認が続くため")
	must(err)
	// 承認はまだなので、期限は変わらない
	var cur time.Time
	must(pool.QueryRow(ctx, `SELECT retain_until FROM fiscal_year WHERE id = $1`, fy).Scan(&cur))
	if cur.Format("2006-01-02") != "2027-03-31" {
		t.Fatalf("retain_until changed before approval: %v", cur)
	}

	// 申請した人は自分では承認できない
	if err := x.Approve(ctx, a1, e.ID); !errors.Is(err, domain.ErrSelfApproval) {
		t.Fatalf("self approval: %v", err)
	}
	// 別の管理者が承認すると、期限が延びる。二度目は決まっている
	must(x.Approve(ctx, a2, e.ID))
	must(pool.QueryRow(ctx, `SELECT retain_until FROM fiscal_year WHERE id = $1`, fy).Scan(&cur))
	if cur.Format("2006-01-02") != "2027-06-30" {
		t.Fatalf("retain_until after approval = %v", cur)
	}
	if err := x.Approve(ctx, a2, e.ID); !errors.Is(err, domain.ErrExtensionDecided) {
		t.Fatalf("second approval: %v", err)
	}
	// 決まった申請は却下できない
	if err := x.Reject(ctx, e.ID); !errors.Is(err, domain.ErrExtensionDecided) {
		t.Fatalf("reject after approval: %v", err)
	}

	// 却下した申請は、期限を変えない
	r, err := x.Request(ctx, a1, fy, time.Date(2027, 9, 30, 0, 0, 0, 0, jst), "別の理由")
	must(err)
	must(x.Reject(ctx, r.ID))
	must(pool.QueryRow(ctx, `SELECT retain_until FROM fiscal_year WHERE id = $1`, fy).Scan(&cur))
	if cur.Format("2006-01-02") != "2027-06-30" {
		t.Fatalf("reject changed retain_until: %v", cur)
	}
}
