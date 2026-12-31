package pg_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/files/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/files/app"
	"github.com/fumikun/hr/services/system/internal/files/domain"
)

// お問い合わせの書き込みから参照されている添付は、孤児の掃除で消さない（23-FR-15）。参照のない古い添付は消す。
func TestDeleteOrphansKeepsInquiryAttachments(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	old := now.Add(-48 * time.Hour)
	owner, fyID, orgID, partID, inqID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'inq-orphan@example.invalid', '後始末', 'student')`, owner)
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 986, 'テスト年度')`, fyID)
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, 'テスト団体', 'club')`, orgID)
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', '模擬店')`, partID, orgID, fyID)
	mustExec(`INSERT INTO inquiry (id, participation_id, subject, status, created_by, created_at, updated_at) VALUES ($1, $2, '件名', 'open', $3, $4, $4)`,
		inqID, partID, owner, old)

	mk := func() app.File {
		return app.File{ID: uuid.New(), OwnerID: owner, Name: "a.pdf", Kind: "pdf", Size: 3, SHA256: "abc", Status: "clean", CreatedAt: old, UpdatedAt: old}
	}
	referenced, orphan := mk(), mk()
	for _, f := range []app.File{referenced, orphan} {
		if err := s.InsertFile(ctx, f); err != nil {
			t.Fatal(err)
		}
		if err := s.PutBlob(ctx, f.ID.String(), []byte("%PD")); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO inquiry_message (id, inquiry_id, author_id, author_side, body, file_ids, created_at) VALUES ($1, $2, $3, 'org', '添付つき', $4::jsonb, $5)`,
		uuid.New(), inqID, owner, `["`+referenced.ID.String()+`"]`, old)

	if _, err := s.DeleteOrphans(ctx, now.Add(-24*time.Hour), now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FileByID(ctx, referenced.ID); err != nil {
		t.Fatalf("お問い合わせから参照されている添付が消えた: %v", err)
	}
	if _, err := s.FileByID(ctx, orphan.ID); err != domain.ErrNotFound {
		t.Fatalf("参照のない古い添付は消えるはず: %v", err)
	}
}
