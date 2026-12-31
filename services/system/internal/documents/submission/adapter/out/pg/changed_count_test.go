package pg_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/documents/submission/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/documents/submission/app"
)

// 変わった数は、提出の ID をまとめて一回で数える。変わっていない項目は数えず、初めての提出は 0。
func TestChangedCountsBatched(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)

	personID, fyID, tplID, verID, reqID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'changed-test@example.invalid', '提出者', 'teacher')`, personID)
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 991, 'テスト年度')`, fyID)
	mustExec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, '販売届', $2)`, tplID, now)
	mustExec(`INSERT INTO form_version (id, template_id, number, schema, published_at) VALUES ($1, $2, 1, $3::jsonb, $4)`,
		verID, tplID, `{"type":"object"}`, now)
	mustExec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, due_at, status, created_at)
VALUES ($1, $2, '販売届', $3, true, $4, 'published', $5)`, reqID, fyID, verID, now.Add(24*time.Hour), now)
	mustExec(`INSERT INTO reviewer_role (key, name) VALUES ('department_staff', '所管部門のスタッフ') ON CONFLICT DO NOTHING`)
	mustExec(`INSERT INTO review_stage (requirement_id, position, role, pass_rule, deadline_business_days) VALUES ($1, 1, 'department_staff', 'one', 3)`, reqID)

	s := pg.NewStore(tx.NewRunner(pool))
	svc := &app.Service{Store: s, Files: nil, Events: nopEvents{}, Now: func() time.Time { return now }}

	newSub := func(name string) uuid.UUID {
		t.Helper()
		partID, org := uuid.New(), uuid.New()
		mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, $2, 'club')`, org, "団体"+name)
		mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', $4)`, partID, org, fyID, name)
		id, err := svc.Create(ctx, partID, reqID, nil)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	addRev := func(sub uuid.UUID, number int, data string) {
		t.Helper()
		mustExec(`INSERT INTO revision (id, submission_id, number, data, file_ids, submitted_by, submitted_at)
VALUES ($1, $2, $3, $4::jsonb, '[]'::jsonb, $5, $6)`, uuid.New(), sub, number, data, personID, now)
	}

	// A: 二回の改訂。a は変わらず、b は変わり、c が増えた → 2
	subA := newSub("A")
	addRev(subA, 1, `{"a":1,"b":2}`)
	addRev(subA, 2, `{"a":1,"b":3,"c":4}`)
	// B: 改訂が一つだけ（初めての提出）→ 0
	subB := newSub("B")
	addRev(subB, 1, `{"a":1}`)
	// C: 改訂がない → 0
	subC := newSub("C")

	got, err := svc.ChangedCounts(ctx, []uuid.UUID{subA, subB, subC})
	if err != nil {
		t.Fatal(err)
	}
	if got[subA] != 2 {
		t.Fatalf("再提出で変わった数: got %d, want 2 (%v)", got[subA], got)
	}
	if got[subB] != 0 || got[subC] != 0 {
		t.Fatalf("初めての提出は 0 のはず: %v", got)
	}
	if empty, err := svc.ChangedCounts(ctx, nil); err != nil || len(empty) != 0 {
		t.Fatalf("空の一覧: %v %v", empty, err)
	}
}
