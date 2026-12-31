package pg_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/documents/adapter/out/pg"
)

// 保存期限（19-FR-61）: 期限の過ぎた年度の回答の中身と審査者のメモを空にする。承認の決定と提出の行は残す。
func TestDataPurgeKeepsDecisions(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	jst := time.FixedZone("JST", 9*3600)
	owner, reviewer, org, tmpl, fv := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	oldFY, newFY := uuid.New(), uuid.New()
	part := uuid.New()
	reqOld, reqNew, subOld, subNew, revOld, revNew, rvOld := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()

	_, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'o@example.test', 'o', 'student'), ($2, 'r@example.test', 'r', 'teacher')`, owner, reviewer)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name, retain_until) VALUES ($1, 1, '第1回', '2026-03-31'), ($2, 2, '第2回', '2027-03-31')`, oldFY, newFY)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'club')`, org)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, status) VALUES ($1, $2, $3, 'shop', '店', 'confirmed')`, part, org, oldFY)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO form_template (id, name, created_at) VALUES ($1, '様式', now())`, tmpl)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO form_version (id, template_id, number, schema) VALUES ($1, $2, 1, '{}')`, fv, tmpl)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, status, created_at) VALUES
($1, $3, '旧', $5, true, 'published', now()), ($2, $4, '新', $5, true, 'published', now())`, reqOld, reqNew, oldFY, newFY, fv)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO submission (id, participation_id, requirement_id, status, draft, updated_at) VALUES
($1, $3, $4, 'approved', '{"name":"山田"}', now()), ($2, $3, $5, 'approved', '{"name":"別"}', now())`, subOld, subNew, part, reqOld, reqNew)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO revision (id, submission_id, number, data, file_ids, submitted_by, submitted_at) VALUES ($1, $2, 1, '{"tel":"000"}', '[]', $3, now())`, revOld, subOld, owner)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO revision (id, submission_id, number, data, file_ids, submitted_by, submitted_at) VALUES ($1, $2, 1, '{"tel":"111"}', '[]', $3, now())`, revNew, subNew, owner)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO review (id, revision_id, stage_ord, reviewer_id, decision, reason, at, reviewer_data) VALUES ($1, $2, 1, $3, 'approve', '', now(), '{"memo":"気になる"}')`, rvOld, revOld, reviewer)
	must(err)
	// 期限を過ぎた提出の審査の下書き（段の書きかけ）も消す
	segs := `[{"personId":"` + reviewer.String() + `","text":"書きかけ"}]`
	_, err = pool.Exec(ctx, `INSERT INTO review_draft (id, submission_id, revision_id, stage_ord, kind, pointer, body, segments, editors, version, created_by, created_at, updated_at)
VALUES ($1, $2, $3, 1, 'comment', '', '書きかけ', $4::jsonb, '[]', 1, $5, now(), now())`, uuid.New(), subOld, revOld, segs, reviewer)
	must(err)

	p := pg.NewDataPurger(tx.NewRunner(pool))
	now := time.Date(2027, 1, 10, 3, 0, 0, 0, jst)
	got, err := p.Purge(ctx, now, true)
	must(err)
	if got["submissions"] != 1 || got["revisions"] != 1 || got["reviewer_notes"] != 1 || got["review_drafts"] != 1 {
		t.Fatalf("dry-run counts = %v", got)
	}
	got, err = p.Purge(ctx, now, false)
	must(err)
	if got["submissions"] != 1 || got["revisions"] != 1 || got["reviewer_notes"] != 1 || got["review_drafts"] != 1 {
		t.Fatalf("purge counts = %v", got)
	}
	var drafts int
	must(pool.QueryRow(ctx, `SELECT count(*) FROM review_draft WHERE submission_id = $1`, subOld).Scan(&drafts))
	if drafts != 0 {
		t.Fatalf("期限を過ぎた提出の下書きが残った: %d", drafts)
	}

	var data string
	must(pool.QueryRow(ctx, `SELECT data::text FROM revision WHERE id = $1`, revOld).Scan(&data))
	if data != "{}" {
		t.Fatalf("old revision data kept: %s", data)
	}
	must(pool.QueryRow(ctx, `SELECT data::text FROM revision WHERE id = $1`, revNew).Scan(&data))
	if data == "{}" {
		t.Fatal("the current year must keep its data")
	}
	var decision, memo string
	must(pool.QueryRow(ctx, `SELECT decision, reviewer_data::text FROM review WHERE id = $1`, rvOld).Scan(&decision, &memo))
	if decision != "approve" || memo != "{}" {
		t.Fatalf("decision %q memo %q: the decision must stay, the memo must go", decision, memo)
	}
	var n int
	must(pool.QueryRow(ctx, `SELECT count(*) FROM revision WHERE id = $1`, revOld).Scan(&n))
	if n != 1 {
		t.Fatal("the revision row itself must stay")
	}
}
