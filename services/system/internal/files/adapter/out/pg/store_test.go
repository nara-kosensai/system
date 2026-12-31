package pg_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/files/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/files/app"
	"github.com/fumikun/hr/services/system/internal/files/domain"
)

// 添付の往復: 情報と中身を保存して読み、状態を変える。
func TestFileRoundTrip(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	owner := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'o@example.test', 'o', 'student')`, owner); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	f := app.File{ID: uuid.New(), OwnerID: owner, Name: "a.pdf", Kind: "pdf", Size: 3, SHA256: "abc", Status: "pending", CreatedAt: now, UpdatedAt: now}
	if err := s.InsertFile(ctx, f); err != nil {
		t.Fatal(err)
	}
	if err := s.PutBlob(ctx, f.ID.String(), []byte("%PD")); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFileStatus(ctx, f.ID, "clean", "", now); err != nil {
		t.Fatal(err)
	}
	got, err := s.FileByID(ctx, f.ID)
	if err != nil || got.Status != "clean" || got.Name != "a.pdf" || got.Size != 3 {
		t.Fatalf("情報の読み: %+v %v", got, err)
	}
	data, err := s.GetBlob(ctx, f.ID.String())
	if err != nil || string(data) != "%PD" {
		t.Fatalf("中身: %q %v", data, err)
	}
}

// 後始末: 古い未参照の情報だけ消す。新しいものと、提出から参照されているものは残す（11-FR-56）。
// app30Days は削除の印から消すまでの期間（domain.PurgeAfterDelete）と同じ。
const app30Days = 30 * 24 * time.Hour

func TestDeleteOrphans(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	owner, fyID, orgID, partID, tplID, verID, reqID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'orphan-test@example.invalid', '後始末', 'teacher')`, owner)
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 988, 'テスト年度')`, fyID)
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, 'テスト団体', 'club')`, orgID)
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name) VALUES ($1, $2, $3, 'shop', '模擬店')`, partID, orgID, fyID)
	mustExec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, '販売届', $2)`, tplID, now)
	mustExec(`INSERT INTO form_version (id, template_id, number, schema, published_at) VALUES ($1, $2, 1, '{"type":"object"}'::jsonb, $3)`, verID, tplID, now)
	mustExec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, required, due_at, status, created_at)
VALUES ($1, $2, '販売届', $3, true, $4, 'published', $5)`, reqID, fyID, verID, now.Add(time.Hour), now)

	mk := func(created time.Time) app.File {
		return app.File{ID: uuid.New(), OwnerID: owner, Name: "a.pdf", Kind: "pdf", Size: 3, SHA256: "abc", Status: "clean", CreatedAt: created, UpdatedAt: created}
	}
	oldOrphan := mk(now.Add(-48 * time.Hour))
	recentOrphan := mk(now.Add(-time.Hour))
	oldDraft := mk(now.Add(-48 * time.Hour))
	oldRev := mk(now.Add(-48 * time.Hour))
	// 様式の雛形（様式の定義の templateFileId に書かれている。入れ子の項目でも）は、古くても残す（11-FR-06）
	oldTpl := mk(now.Add(-48 * time.Hour))
	for _, f := range []app.File{oldOrphan, recentOrphan, oldDraft, oldRev, oldTpl} {
		if err := s.InsertFile(ctx, f); err != nil {
			t.Fatal(err)
		}
		if err := s.PutBlob(ctx, f.ID.String(), []byte("%PDF")); err != nil {
			t.Fatal(err)
		}
	}
	subID := uuid.New()
	mustExec(`INSERT INTO submission (id, participation_id, requirement_id, status, reason, current_stage, late, draft, draft_file_ids, version, updated_at, reviewer_draft, draft_sensitive)
VALUES ($1, $2, $3, 'draft', '', 0, false, '{}'::jsonb, $4::jsonb, 1, $5, '{}'::jsonb, NULL)`,
		subID, partID, reqID, `["`+oldDraft.ID.String()+`"]`, now)
	mustExec(`INSERT INTO revision (id, submission_id, number, data, file_ids, submitted_by, submitted_at, sensitive)
VALUES ($1, $2, 1, '{}'::jsonb, $3::jsonb, $4, $5, NULL)`, uuid.New(), subID, `["`+oldRev.ID.String()+`"]`, owner, now)

	mustExec(`INSERT INTO form_version (id, template_id, number, schema, published_at) VALUES ($1, $2, 2, $3::jsonb, NULL)`, uuid.New(), tplID,
		`{"properties":{"form":{"type":"object","properties":{"blank":{"type":"string","format":"file-ref","templateFileId":"`+oldTpl.ID.String()+`"}}}}}`)

	n, err := s.DeleteOrphans(ctx, now.Add(-24*time.Hour), now)
	if err != nil || n != 1 {
		t.Fatalf("消した数: %d %v（want 1）", n, err)
	}
	if _, err := s.FileByID(ctx, oldOrphan.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("古い未参照の情報が残った: %v", err)
	}
	if _, err := s.GetBlob(ctx, oldOrphan.ID.String()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("中身が残った: %v", err)
	}
	for _, f := range []app.File{recentOrphan, oldDraft, oldRev, oldTpl} {
		if _, err := s.FileByID(ctx, f.ID); err != nil {
			t.Fatalf("残すべき情報が消えた: %v", err)
		}
	}
}

// 見本の待ち: 待ちの一件を取って保存し、状態（previewStatus）と暗号化の印を読める。
func TestPreviewQueueRoundTrip(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	owner := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'pv@example.test', 'pv', 'student')`, owner); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	f := app.File{ID: uuid.New(), OwnerID: owner, Name: "予算.docx", Kind: "docx", Size: 3, SHA256: "abc", Status: "clean", Encrypted: true, CreatedAt: now, UpdatedAt: now}
	if err := s.InsertFile(ctx, f); err != nil {
		t.Fatal(err)
	}
	if err := s.PutBlob(ctx, f.ID.String(), []byte("docx")); err != nil {
		t.Fatal(err)
	}
	if got, err := s.FileByID(ctx, f.ID); err != nil || !got.Encrypted || got.PreviewStatus != app.PreviewNone {
		t.Fatalf("暗号化の印か見本の状態: %+v %v", got, err)
	}
	g := app.File{ID: uuid.New(), OwnerID: owner, Name: "表.xlsx", Kind: "xlsx", Size: 3, SHA256: "abc", Status: "clean", CreatedAt: now, UpdatedAt: now}
	if err := s.InsertFile(ctx, g); err != nil {
		t.Fatal(err)
	}
	if err := s.PutBlob(ctx, g.ID.String(), []byte("xlsx")); err != nil {
		t.Fatal(err)
	}
	if err := s.InsertPreview(ctx, g.ID, now); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.FileByID(ctx, g.ID); got.PreviewStatus != app.PreviewQueued {
		t.Fatalf("待ちの状態: %q", got.PreviewStatus)
	}
	did, err := s.WorkPreview(ctx, func(_ context.Context, job app.PreviewJob) app.PreviewResult {
		if job.FileID != g.ID || job.Name != "表.xlsx" || job.Backend != app.BackendDB || job.Key != g.ID.String() {
			t.Errorf("作業の中身: %+v", job)
		}
		return app.PreviewResult{Status: app.PreviewDone, Data: []byte("%PDF")}
	})
	if err != nil || !did {
		t.Fatalf("作業: %v %v", did, err)
	}
	status, data, err := s.PreviewByID(ctx, g.ID)
	if err != nil || status != app.PreviewDone || string(data) != "%PDF" {
		t.Fatalf("見本: %q %q %v", status, data, err)
	}
	if did, _ := s.WorkPreview(ctx, func(context.Context, app.PreviewJob) app.PreviewResult { return app.PreviewResult{} }); did {
		t.Fatal("待ちがないのに作業した")
	}
}

// R2 の行: 孤立は削除の印だけ付く（中身は30日後に消す。19-NFR-21）。印から30日を過ぎたものだけ消す候補になり、消すと行も消える。
func TestR2OrphanSoftDeleteAndPurgeList(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	owner := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'r2@example.test', 'r2', 'student')`, owner); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	id := uuid.New()
	f := app.File{ID: id, OwnerID: owner, Name: "a.pdf", Kind: "pdf", Size: 3, SHA256: "abc", Status: "clean", Backend: app.BackendR2,
		Key: "files/" + id.String(), ThumbKey: "files/" + id.String() + ".thumb", CreatedAt: now.Add(-48 * time.Hour), UpdatedAt: now}
	if err := s.InsertFile(ctx, f); err != nil {
		t.Fatal(err)
	}
	if n, err := s.DeleteOrphans(ctx, now.Add(-24*time.Hour), now); err != nil || n != 1 {
		t.Fatalf("孤立の数: %d %v", n, err)
	}
	got, err := s.FileByID(ctx, id)
	if err != nil || got.DeletedAt == nil || !got.DeletedAt.Equal(now) {
		t.Fatalf("削除の印: %+v %v", got, err)
	}
	// 呼ぶ側は「今から30日前」を渡す（PurgeDeleted と同じ）。29日後の時点では、まだ候補にならない
	if list, _ := s.ListPurgeable(ctx, now.Add(29*24*time.Hour).Add(-app30Days), 10); len(list) != 0 {
		t.Fatal("30日たつ前に消す候補になった")
	}
	list, err := s.ListPurgeable(ctx, now.Add(31*24*time.Hour).Add(-app30Days), 10)
	if err != nil || len(list) != 1 || list[0].Key != "files/"+id.String() || list[0].ThumbKey == "" {
		t.Fatalf("消す候補: %+v %v", list, err)
	}
	if err := s.DeleteRow(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FileByID(ctx, id); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("行が残った: %v", err)
	}
}

// 移行: 保存先を切り替えると、一覧（db の行）から外れる。
func TestSwitchBackendLeavesDBList(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	owner := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, 'mv@example.test', 'mv', 'student')`, owner); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	f := app.File{ID: uuid.New(), OwnerID: owner, Name: "a.pdf", Kind: "pdf", Size: 3, SHA256: "abc", Status: "clean", CreatedAt: now, UpdatedAt: now}
	if err := s.InsertFile(ctx, f); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListBackend(ctx, app.BackendDB, uuid.Nil, 10)
	if err != nil || len(list) != 1 || list[0].Key != f.ID.String() {
		t.Fatalf("db の一覧: %+v %v", list, err)
	}
	if err := s.SwitchBackend(ctx, f.ID, app.BackendR2, "files/"+f.ID.String(), now); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.ListBackend(ctx, app.BackendDB, uuid.Nil, 10); len(list) != 0 {
		t.Fatalf("切り替えたのに一覧に残った: %+v", list)
	}
	if got, _ := s.FileByID(ctx, f.ID); got.Backend != app.BackendR2 || got.Key != "files/"+f.ID.String() {
		t.Fatalf("保存先: %+v", got)
	}
}
