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

// 保存期限（19-FR-61）: 期限を過ぎた年度の提出ファイルの中身だけを消す。期限の年度はまだ残す。dry-run は消さない。
func TestFilePurgeOnlyExpiredYears(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	owner, org, tmpl, fvID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	oldFY, newFY, part := uuid.New(), uuid.New(), uuid.New()
	reqOld, reqNew, subOld, subNew, revOld := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	fOldDraft, fOldRev, fNew := uuid.New(), uuid.New(), uuid.New()

	_, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, $2, 'x', 'student')`, owner, owner.String()+"@example.test")
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name, retain_until) VALUES ($1, 1, '第1回', '2026-03-31'), ($2, 2, '第2回', '2027-03-31')`, oldFY, newFY)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'club')`, org)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, status) VALUES ($1, $2, $3, 'shop', '店', 'confirmed')`, part, org, oldFY)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO form_template (id, name, created_at) VALUES ($1, '様式', now())`, tmpl)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO form_version (id, template_id, number, schema) VALUES ($1, $2, 1, '{}')`, fvID, tmpl)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, status, created_at) VALUES
($1, $3, '旧', $5, true, 'published', now()), ($2, $4, '新', $5, true, 'published', now())`, reqOld, reqNew, oldFY, newFY, fvID)
	must(err)
	// 旧年度: 下書きに1つ、改訂に1つのファイル。新年度: 1つのファイル。
	// R2 の添付（旧年度の改訂に付く）: 中身と、そのサムネイルは即座に消す（19-FR-61）
	fR2 := uuid.New()
	_, err = pool.Exec(ctx, `INSERT INTO file_object (id, owner_id, name, kind, size, sha256, status, created_at, updated_at, storage_backend, storage_key, thumb_key)
VALUES ($1, $2, 'r2.png', 'png', 1, 'x', 'clean', now(), now(), 'r2', $3, $4)`, fR2, owner, "files/"+fR2.String(), "files/"+fR2.String()+".thumb")
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO submission (id, participation_id, requirement_id, status, draft_file_ids, updated_at) VALUES
($1, $3, $4, 'approved', $5::jsonb, now()), ($2, $3, $6, 'approved', $7::jsonb, now())`,
		subOld, subNew, part, reqOld, `["`+fOldDraft.String()+`"]`, reqNew, `["`+fNew.String()+`"]`)
	must(err)
	_, err = pool.Exec(ctx, `INSERT INTO revision (id, submission_id, number, data, file_ids, submitted_by, submitted_at) VALUES ($1, $2, 1, '{}', $3::jsonb, $4, now())`,
		revOld, subOld, `["`+fOldRev.String()+`","`+fR2.String()+`"]`, owner)
	must(err)
	for _, f := range []uuid.UUID{fOldDraft, fOldRev, fNew} {
		_, err = pool.Exec(ctx, `INSERT INTO file_object (id, owner_id, name, kind, size, sha256, status, created_at, updated_at) VALUES ($1, $2, 'f', 'pdf', 1, 'x', 'clean', now(), now())`, f, owner)
		must(err)
		_, err = pool.Exec(ctx, `INSERT INTO file_blob (file_id, data) VALUES ($1, '\x00')`, f)
		must(err)
	}

	obj := &recDeleter{}
	p := pg.NewFilePurger(tx.NewRunner(pool), obj)
	now := time.Date(2027, 1, 10, 3, 0, 0, 0, time.FixedZone("JST", 9*3600))
	blobs := func() int {
		var n int
		must(pool.QueryRow(ctx, `SELECT count(*) FROM file_blob`).Scan(&n))
		return n
	}

	// dry-run: 旧年度の2件（DB）と R2 の1件を数えるが、消さない
	got, err := p.Purge(ctx, now, true)
	must(err)
	if got["files"] != 3 || blobs() != 3 || len(obj.keys) != 0 {
		t.Fatalf("dry-run counts = %v, blobs = %d, deleted = %v", got, blobs(), obj.keys)
	}

	got, err = p.Purge(ctx, now, false)
	must(err)
	if got["files"] != 3 || blobs() != 1 {
		t.Fatalf("purge counts = %v, blobs = %d; want 3 and 1 (the new year's blob stays)", got, blobs())
	}
	// R2 の原本とサムネイルは消え、行の鍵は空になる（行は残る）
	if len(obj.keys) != 2 || obj.keys[0] != "files/"+fR2.String() || obj.keys[1] != "files/"+fR2.String()+".thumb" {
		t.Fatalf("R2 deletions = %v", obj.keys)
	}
	var key string
	must(pool.QueryRow(ctx, `SELECT storage_key FROM file_object WHERE id = $1`, fR2).Scan(&key))
	if key != "" {
		t.Fatalf("storage_key should be cleared, got %q", key)
	}
	// file_object の行（名前・大きさ・確認値）は消さない
	var n int
	must(pool.QueryRow(ctx, `SELECT count(*) FROM file_object`).Scan(&n))
	if n != 4 {
		t.Fatalf("file_object rows = %d, want 4 (metadata kept)", n)
	}
}

// recDeleter は消した鍵を覚える R2 の代わり。
type recDeleter struct{ keys []string }

func (r *recDeleter) DeleteBlob(_ context.Context, key string) error {
	r.keys = append(r.keys, key)
	return nil
}
