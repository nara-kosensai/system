package pg_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/directory/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

func TestMicrosoftStudentAndMembershipRequests(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	y, org, p, person := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, y); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'class')`, org); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, status, updated_at)
VALUES ($1, $2, $3, 'shop', '店', 'applied', now())`, p, org, y); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'p@example.test', '学生', 'student')`, person); err != nil {
		t.Fatal(err)
	}

	if ok, err := s.IsMicrosoftStudent(ctx, person); err != nil || ok {
		t.Fatalf("Microsoft 連携のない人が学生扱い: %v %v", ok, err)
	}
	// 学校の Microsoft の連携は Kosensai ID が持ち、ログインと account.updated で写す（提供元の名前だけ）
	if _, err := pool.Exec(ctx, `UPDATE person SET microsoft_linked = true WHERE id = $1`, person); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.IsMicrosoftStudent(ctx, person); err != nil || !ok {
		t.Fatalf("Microsoft 連携の学生を判定できない: %v %v", ok, err)
	}
	// 学生でなければ、連携があっても通さない（10-FR-79）
	if _, err := pool.Exec(ctx, `UPDATE person SET affiliation = 'teacher' WHERE id = $1`, person); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.IsMicrosoftStudent(ctx, person); err != nil || ok {
		t.Fatalf("学生でない人が学生扱い: %v %v", ok, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE person SET affiliation = 'student' WHERE id = $1`, person); err != nil {
		t.Fatal(err)
	}

	if _, err := pool.Exec(ctx, `INSERT INTO membership_request (id, participation_id, person_id, requested_at) VALUES (gen_random_uuid(), $1, $2, now())`, p, person); err != nil {
		t.Fatal(err)
	}
	// 一覧には表示名が入り、消すと残らない
	reqs, err := s.MembershipRequests(ctx, p)
	if err != nil || len(reqs) != 1 || reqs[0].PersonID != person || reqs[0].DisplayName != "学生" {
		t.Fatalf("申請の一覧: %+v %v", reqs, err)
	}
	if _, err := s.TakeMembershipRequest(ctx, p, reqs[0].ID); err != nil {
		t.Fatal(err)
	}
	// 同じ申請は二度取れない
	if _, err := s.TakeMembershipRequest(ctx, p, reqs[0].ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("二度取れた: %v", err)
	}
	if reqs, _ := s.MembershipRequests(ctx, p); len(reqs) != 0 {
		t.Fatalf("消した後の申請: %+v", reqs)
	}
}
