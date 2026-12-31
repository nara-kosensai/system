package pg_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/directory/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/directory/app"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// 承認が規則で失敗したら、申請は消えないまま残る（一つのトランザクション）。成功なら所属になり、申請は消える。
func TestApprovalRollsBackOnRuleViolation(t *testing.T) {
	pool := testdb.New(t, true)
	r := tx.NewRunner(pool)
	s := pg.NewStore(r)
	svc := &app.Service{Store: s, Now: time.Now}
	ctx := context.Background()
	y, org, p, rep, applicant := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, y)
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'class')`, org)
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, status, updated_at)
VALUES ($1, $2, $3, 'shop', '店', 'applied', now())`, p, org, y)
	mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'rep@example.test', '代表', 'student'), ($2, 'app@example.test', '申請', 'student')`, rep, applicant)
	mustExec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'representative')`, uuid.New(), p, rep)
	mustExec(`INSERT INTO membership_request (id, participation_id, person_id, requested_at) VALUES (gen_random_uuid(), $1, $2, now())`, p, applicant)
	reqs, err := svc.ListMembershipRequests(ctx, rep, false, p)
	if err != nil || len(reqs) != 1 {
		t.Fatalf("申請の一覧: %+v %v", reqs, err)
	}

	// 学年が未登録なので、管理者でも模擬店の代表者にはできない（規則違反）。申請は残る。
	if _, err := svc.ApproveMembershipRequest(ctx, rep, true, p, reqs[0].ID, domain.RoleRepresentative); err == nil {
		t.Fatal("規則違反なのに承認できた")
	}
	if left, _ := svc.ListMembershipRequests(ctx, rep, false, p); len(left) != 1 {
		t.Fatalf("失敗した承認で申請が消えた: %+v", left)
	}

	// 正しい役割なら、所属になり、申請は消える
	if _, err := svc.ApproveMembershipRequest(ctx, rep, false, p, reqs[0].ID, domain.RoleMember); err != nil {
		t.Fatalf("承認: %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM membership WHERE participation_id = $1 AND person_id = $2`, p, applicant).Scan(&n); err != nil || n != 1 {
		t.Fatalf("所属の数: %d %v", n, err)
	}
	if left, _ := svc.ListMembershipRequests(ctx, rep, false, p); len(left) != 0 {
		t.Fatalf("承認後も申請が残った: %+v", left)
	}
	// 消えた申請はもう承認できない
	if _, err := svc.ApproveMembershipRequest(ctx, rep, false, p, reqs[0].ID, domain.RoleMember); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("二度承認できた: %v", err)
	}
}
