package pg_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/documents/submission/adapter/out/pg"
)

// 11-FR-86: 参加の提出は出せる役割の人だけ、回答者ごとの提出は本人だけに届く。
func TestSubmissionRecipients(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	fy, org, part, tpl, ver, req := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	rep, member, forOrg, forMember := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 986, 'テスト年度')`, fy)
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'club')`, org)
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', '店')`, part, org, fy)
	mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'rcp1@example.invalid', '代表', 'student'), ($2, 'rcp2@example.invalid', '構成員', 'student')`, rep, member)
	mustExec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'representative'), ($4, $2, $5, 'seller')`, uuid.New(), part, rep, uuid.New(), member)
	mustExec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, '届', $2)`, tpl, now)
	mustExec(`INSERT INTO form_version (id, template_id, number, schema, published_at) VALUES ($1, $2, 1, '{"type":"object"}'::jsonb, $3)`, ver, tpl, now)
	mustExec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, target_kinds, required, status, created_at) VALUES ($1, $2, '届', $3, '{shop}', true, 'published', $4)`, req, fy, ver, now)
	mustExec(`INSERT INTO submission (id, participation_id, requirement_id, status, updated_at) VALUES ($1, $2, $3, 'returned', $4)`, forOrg, part, req, now)
	mustExec(`INSERT INTO submission (id, participation_id, requirement_id, status, updated_at, respondent_person_id) VALUES ($1, $2, $3, 'returned', $4, $5)`, forMember, part, req, now, member)

	st := pg.NewStore(&tx.PgxRunner{Pool: pool})
	for id, want := range map[uuid.UUID]uuid.UUID{forOrg: rep, forMember: member} {
		got, err := st.SubmissionRecipients(ctx, id)
		if err != nil || len(got) != 1 || got[0].PersonID != want || got[0].ParticipationID != part {
			t.Fatalf("got %+v err %v want %s", got, err, want)
		}
	}
}
