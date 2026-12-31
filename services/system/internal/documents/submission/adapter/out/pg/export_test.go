package pg_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/documents/submission/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/documents/submission/app"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// 出力（13-FR-20・23・24）: 依頼から作成・取り出し・期限・掃除。出展者リストは出展可だけ。ZIP は承認済みの最新の改訂。
func TestExportLifecycle(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	clock := now
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	person := func(name string) uuid.UUID {
		id := uuid.New()
		mustExec(`INSERT INTO person (id, email, display_name, affiliation) VALUES ($1, $2, $3, 'teacher')`, id, id.String()+"@export.example.invalid", name)
		return id
	}
	staff, outsider, rep, teacher := person("スタッフ"), person("外の人"), person("代表者"), person("担当教員")

	fy, tpl, ver := uuid.New(), uuid.New(), uuid.New()
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 981, '出力年度')`, fy)
	mustExec(`INSERT INTO reviewer_role (key, name) VALUES ('department_staff', '所管部門のスタッフ') ON CONFLICT DO NOTHING`)
	mustExec(`INSERT INTO role_assignment (fiscal_year_id, role, person_id) VALUES ($1, 'department_staff', $2)`, fy, staff)
	mustExec(`INSERT INTO form_template (id, name, created_at) VALUES ($1, '届', $2)`, tpl, now)
	mustExec(`INSERT INTO form_version (id, template_id, number, schema, published_at) VALUES ($1, $2, 1, '{"type":"object"}'::jsonb, $3)`, ver, tpl, now)

	orgA, orgB, orgC := uuid.New(), uuid.New(), uuid.New()
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, 'A団体', 'club'), ($2, 'B団体', 'club'), ($3, 'C団体', 'club')`, orgA, orgB, orgC)
	partA, partB, partC := uuid.New(), uuid.New(), uuid.New()
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, status, location, customer_code) VALUES
	  ($1, $2, $4, 'exhibit', '=展示A', 'ready', '体育館', 'K-1'),
	  ($3, $5, $4, 'exhibit', '申込中', 'applied', NULL, NULL),
	  ($6, $7, $4, 'exhibit', '展示C', 'ready', NULL, NULL)`, partA, orgA, partB, fy, orgB, partC, orgC)
	mustExec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES ($1, $2, $3, 'representative')`, uuid.New(), partA, rep)
	mustExec(`INSERT INTO participation_advisor (participation_id, person_id, fiscal_year_id) VALUES ($1, $2, $3)`, partA, teacher, fy)

	// 要件（公開済み）と、A の承認済みの提出（改訂は二つ。最新の改訂の添付だけ入る）、C の提出（承認前）
	req := uuid.New()
	mustExec(`INSERT INTO requirement (id, fiscal_year_id, name, form_version_id, target_kinds, required, due_at, status, created_at)
	  VALUES ($1, $2, '販売届', $3, '{}', true, NULL, 'published', $4)`, req, fy, ver, now)
	file, fileOld := uuid.New(), uuid.New()
	mustExec(`INSERT INTO file_object (id, owner_id, name, kind, size, sha256, status, created_at, updated_at) VALUES
	  ($1, $3, '図面.pdf', 'pdf', 3, 'x', 'clean', $4, $4), ($2, $3, '古い.pdf', 'pdf', 3, 'x', 'clean', $4, $4)`, file, fileOld, staff, now)
	mustExec(`INSERT INTO file_blob (file_id, data) VALUES ($1, $2), ($3, $4)`, file, []byte("PDF-new"), fileOld, []byte("PDF-old"))
	subA, subC := uuid.New(), uuid.New()
	mustExec(`INSERT INTO submission (id, participation_id, requirement_id, status, current_stage, late, version, updated_at)
	  VALUES ($1, $2, $3, 'approved', 0, false, 1, $4), ($5, $6, $3, 'submitted', 1, false, 1, $4)`, subA, partA, req, now, subC, partC)
	mustExec(`INSERT INTO revision (id, submission_id, number, data, file_ids, submitted_by, submitted_at) VALUES
	  ($1, $2, 1, '{"name":"旧"}'::jsonb, jsonb_build_array($3::text), $4, $5),
	  ($6, $2, 2, '{"name":"新"}'::jsonb, jsonb_build_array($7::text), $4, $5),
	  ($8, $9, 1, '{"name":"C"}'::jsonb, '[]'::jsonb, $4, $5)`,
		uuid.New(), subA, fileOld, staff, now, uuid.New(), file, uuid.New(), subC)

	runner := tx.NewRunner(pool)
	svc := &app.Service{Store: pg.NewStore(runner), Board: pg.NewBoard(runner), Exports: pg.NewExports(runner), Now: func() time.Time { return clock }}
	staffV, outsiderV := app.Viewer{PersonID: staff, IsAdmin: true}, app.Viewer{PersonID: outsider}
	// 管理者でないスタッフは PDF だけ。CSV と ZIP は依頼できない（13-FR-29）
	plainStaff := app.Viewer{PersonID: staff}

	// 依頼: スタッフは作れる。ほかの人は 404（存在を隠す）
	if _, err := svc.RequestExport(ctx, outsiderV, app.ExportRequest{Kind: app.ExportKindExhibitorList, FiscalYearID: fy}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("スタッフでない人の依頼: %v", err)
	}
	for _, in := range []app.ExportRequest{{Kind: app.ExportKindExhibitorList, FiscalYearID: fy}, {Kind: app.ExportKindDocumentsZip, FiscalYearID: fy, RequirementID: &req}} {
		if _, err := svc.RequestExport(ctx, plainStaff, in); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("スタッフが %s を依頼できた: %v", in.Kind, err)
		}
	}
	exh, err := svc.RequestExport(ctx, staffV, app.ExportRequest{Kind: app.ExportKindExhibitorList, FiscalYearID: fy})
	if err != nil || exh.State != app.ExportQueued || !exh.ExpiresAt.Equal(now.Add(app.ExportTTL)) {
		t.Fatalf("出展者リストの依頼: %+v %v", exh, err)
	}
	clock = now.Add(time.Second)
	zipReq, err := svc.RequestExport(ctx, staffV, app.ExportRequest{Kind: app.ExportKindDocumentsZip, FiscalYearID: fy, RequirementID: &req})
	if err != nil {
		t.Fatal(err)
	}

	// 作る: 順番に一件ずつ。出展者リストは出展可の二件だけ（申込中は入らない）
	e1, ok, err := svc.WorkExport(ctx)
	if err != nil || !ok || e1.ID != exh.ID || e1.State != app.ExportDone || e1.Name != "981年度_出展者リスト.csv" {
		t.Fatalf("出展者リストを作る: %+v %v %v", e1, ok, err)
	}
	csvText := string(e1.Data)
	if !strings.Contains(csvText, "A団体,'=展示A,展示,体育館,代表者,担当教員,K-1") || !strings.Contains(csvText, "C団体,展示C") || strings.Contains(csvText, "申込中") {
		t.Errorf("出展者リストの中身: %q", csvText)
	}

	// 書類の ZIP: 承認済みの最新の改訂の添付と、JSON
	e2, ok, err := svc.WorkExport(ctx)
	if err != nil || !ok || e2.ID != zipReq.ID || e2.State != app.ExportDone {
		t.Fatalf("書類の ZIP を作る: %+v %v %v", e2, ok, err)
	}
	if e2.Name != "981年度_販売届_書類.zip" {
		t.Errorf("zip name = %q", e2.Name)
	}
	names := zipNames(t, e2.Data)
	wantFile := "981年度_販売届_A団体_第2版.pdf"
	if len(names) != 2 || names[0] != wantFile || names[1] != "981年度_販売届_A団体_第2版.json" {
		t.Errorf("zip entries = %v", names)
	}
	if got := zipBody(t, e2.Data, wantFile); got != "PDF-new" {
		t.Errorf("zip の中身（最新の改訂の添付）: %q", got)
	}
	if _, ok, err := svc.WorkExport(ctx); err != nil || ok {
		t.Errorf("待ちがないのに作った: %v %v", ok, err)
	}

	// 取り出し: 依頼した人だけ。24時間のあいだ
	if _, err := svc.ExportOf(ctx, outsiderV, exh.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("ほかの人の状態: %v", err)
	}
	if _, err := svc.ExportContent(ctx, outsiderV, exh.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("ほかの人の取り出し: %v", err)
	}
	st, err := svc.ExportOf(ctx, staffV, exh.ID)
	if err != nil || st.State != app.ExportDone || st.Name == "" {
		t.Fatalf("状態: %+v %v", st, err)
	}
	clock = now.Add(23 * time.Hour)
	// 作ったあとで管理者を外れた人は、CSV を取り出せない
	if _, err := svc.ExportContent(ctx, plainStaff, exh.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("管理者でない人が CSV を取り出せた: %v", err)
	}
	got, err := svc.ExportContent(ctx, staffV, exh.ID)
	if err != nil || !bytes.HasPrefix(got.Data, []byte("\ufeff")) || got.ContentType != "text/csv; charset=utf-8" {
		t.Fatalf("24時間以内の取り出し: %v", err)
	}
	after, err := svc.ExportOf(ctx, staffV, exh.ID)
	if err != nil || after.DownloadedAt == nil {
		t.Errorf("取り出した時刻が残らない: %+v %v", after, err)
	}

	// 期限: 作り終えてから24時間を過ぎたら取り出せない。行は7日で消す
	clock = now.Add(25 * time.Hour)
	if _, err := svc.ExportContent(ctx, staffV, exh.ID); !errors.Is(err, app.ErrExportExpired) {
		t.Errorf("24時間を過ぎた取り出し: %v", err)
	}
	if n, err := svc.CleanupExports(ctx); err != nil || n != 0 {
		t.Errorf("7日前の行（まだ）: %d %v", n, err)
	}
	clock = now.Add(8 * 24 * time.Hour)
	if n, err := svc.CleanupExports(ctx); err != nil || n != 2 {
		t.Errorf("期限を過ぎた行を消す: %d %v", n, err)
	}
	if _, err := svc.ExportOf(ctx, staffV, exh.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("消えたあとの状態: %v", err)
	}

	// 種類が決まりに合わない依頼は受けない
	if _, err := svc.RequestExport(ctx, staffV, app.ExportRequest{Kind: app.ExportKindDocumentsZip, FiscalYearID: fy}); !errors.Is(err, app.ErrExportRequest) {
		t.Errorf("要件のない ZIP の依頼: %v", err)
	}
}

// zipNames は ZIP の中の名前を順番に返す。
func zipNames(t *testing.T, data []byte) []string {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range r.File {
		if f.Flags&0x800 == 0 {
			t.Errorf("UTF-8 の旗がない: %q", f.Name)
		}
		out = append(out, f.Name)
	}
	return out
}

// zipBody は名前の中身を返す。
func zipBody(t *testing.T, data []byte, name string) string {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range r.File {
		if f.Name == name {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			defer rc.Close()
			b, _ := io.ReadAll(rc)
			return string(b)
		}
	}
	return ""
}
