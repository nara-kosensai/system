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

// お知らせの添付と、資料のファイル（前の版も）は、孤児の掃除で消さない（12-FR-36・25-FR-07）。参照のない古い添付は消す。
func TestDeleteOrphansKeepsAnnouncementAttachments(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	old := now.Add(-48 * time.Hour)
	owner, fyID, orgID, annID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'ann-orphan@example.invalid', '後始末', 'student')`, owner)
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 985, 'テスト年度')`, fyID)
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, 'テスト団体', 'club')`, orgID)

	mk := func() app.File {
		return app.File{ID: uuid.New(), OwnerID: owner, Name: "a.pdf", Kind: "pdf", Size: 3, SHA256: "abc", Status: "clean", CreatedAt: old, UpdatedAt: old}
	}
	referenced, material, orphan := mk(), mk(), mk()
	for _, f := range []app.File{referenced, material, orphan} {
		if err := s.InsertFile(ctx, f); err != nil {
			t.Fatal(err)
		}
		if err := s.PutBlob(ctx, f.ID.String(), []byte("%PD")); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO announcement (id, fiscal_year_id, sent_by, title, body, link, targets, recipient_count, created_at, sent_at, file_ids)
VALUES ($1, $2, $3, '説明会', '', '', '[]'::jsonb, 0, $4, $4, $5::jsonb)`, annID, fyID, owner, old, `["`+referenced.ID.String()+`"]`)
	matID := uuid.New()
	mustExec(`INSERT INTO material (id, fiscal_year_id, title, target_kinds, current_version, created_by, created_at, updated_at) VALUES ($1, $2, '資料', '{shop}', 2, $3, $4, $4)`,
		matID, fyID, owner, old)
	mustExec(`INSERT INTO material_version (material_id, number, file_id, created_by, created_at) VALUES ($1, 1, $2, $3, $4)`, matID, material.ID, owner, old)

	if _, err := s.DeleteOrphans(ctx, now.Add(-24*time.Hour), now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FileByID(ctx, referenced.ID); err != nil {
		t.Fatalf("お知らせに添付されているファイルが消えた: %v", err)
	}
	if _, err := s.FileByID(ctx, material.ID); err != nil {
		t.Fatalf("資料の前の版のファイルが消えた: %v", err)
	}
	if _, err := s.FileByID(ctx, orphan.ID); err != domain.ErrNotFound {
		t.Fatalf("参照のない古いファイルは消えるはず: %v", err)
	}
}
