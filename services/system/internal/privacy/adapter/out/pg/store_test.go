package pg_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/privacy/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/privacy/app"
)

// 本人のデータ（19-FR-64）: 本人が出したものだけを返し、他の人の改訂・添付は入れない。
func TestExportOnlyOwnRecords(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	me, other, org, part, fy, tmpl, fv := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	req, subMine, subOther, revMine, revOther, fMine, fOther := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()

	_, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'me@example.test', '本人', 'student'), ($2, 'other@example.test', '他人', 'student')`, me, other)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, fy)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO person_term (person_id, fiscal_year_id, grade, class_name) VALUES ($1, $2, 2, 'A')`, me, fy)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'club')`, org)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, status) VALUES ($1, $2, $3, 'shop', '店', 'confirmed')`, part, org, fy)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO membership (id, participation_id, person_id, role) VALUES (gen_random_uuid(), $1, $2, 'member')`, part, me)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO form_template (id, name, created_at) VALUES ($1, '様式', now())`, tmpl)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO form_version (id, template_id, number, schema) VALUES ($1, $2, 1, '{}')`, fv, tmpl)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, status, created_at) VALUES ($1, $2, '申込', $3, true, 'published', now())`, req, fy, fv)
	must(err)
	// 本人の提出（改訂は本人のもの）と、他の人の提出（同じ要件の別の提出）
	_, err = pool.Exec(ctx, `INSERT INTO submission (id, participation_id, requirement_id, respondent_person_id, status, updated_at) VALUES ($1, $3, $4, $5, 'approved', now()), ($2, $3, $4, $6, 'approved', now())`,
		subMine, subOther, part, req, me, other)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO revision (id, submission_id, number, data, file_ids, submitted_by, submitted_at) VALUES
($1, $3, 1, '{"a":1}', $5::jsonb, $6, now()), ($2, $4, 1, '{"secret":"他人"}', $7::jsonb, $8, now())`,
		revMine, revOther, subMine, subOther, `["`+fMine.String()+`"]`, me, `["`+fOther.String()+`"]`, other)
	must(err)
	for _, f := range []struct {
		id, owner uuid.UUID
		name      string
	}{{fMine, me, "申込書.pdf"}, {fOther, other, "他人の書類.pdf"}} {
		_, err = pool.Exec(ctx, `INSERT INTO file_object (id, owner_id, name, kind, size, sha256, status, created_at, updated_at) VALUES ($1, $2, $3, 'pdf', 7, 'x', 'clean', now(), now())`, f.id, f.owner, f.name)
		must(err)
	}

	svc := &app.Service{Store: pg.NewStore(tx.NewRunner(pool)), Now: func() time.Time { return time.Unix(0, 0) }}
	got, err := svc.Export(ctx, me.String())
	must(err)
	if got.Person.Email != "me@example.test" || got.Person.DisplayName != "本人" {
		t.Errorf("person = %+v", got.Person)
	}
	if len(got.Terms) != 1 || got.Terms[0].Grade == nil || *got.Terms[0].Grade != 2 {
		t.Errorf("terms = %+v", got.Terms)
	}
	if len(got.Memberships) != 1 || got.Memberships[0].Role != "member" {
		t.Errorf("memberships = %+v", got.Memberships)
	}
	if len(got.Submissions) != 1 {
		t.Fatalf("submissions = %d, want 1 (only my own)", len(got.Submissions))
	}
	raw, _ := json.Marshal(got)
	for _, leak := range []string{"other@example.test", "他人", "secret", "他人の書類.pdf"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("export leaked %q: %s", leak, raw)
		}
	}
	var mine app.Submission
	for _, s := range got.Submissions {
		if len(s.Revisions) == 1 {
			mine = s
		}
	}
	if len(mine.Revisions) != 1 || len(mine.Revisions[0].Files) != 1 || mine.Revisions[0].Files[0].Name != "申込書.pdf" {
		t.Errorf("own revision files = %+v", mine.Revisions)
	}
}
