package pg_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/documents/submission/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/documents/submission/app"
)

// 記録だけを残す出来事の送り先（依頼の記録の検査用）
type topicRecorder struct{ topics []string }

func (r *topicRecorder) Publish(_ context.Context, topic string, _ uuid.UUID, _ any) error {
	r.topics = append(r.topics, topic)
	return nil
}

// 名札の行（13-FR-21）: ready の参加だけ、決まった役割だけ。廃止した名簿の行は取り出せない
func TestNameTagRowsAndRemovedRosterRows(t *testing.T) {
	pool := testdb.New(t, true)
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	person := func(name, kana string) uuid.UUID {
		id := uuid.New()
		mustExec(`INSERT INTO person (id, email, display_name, affiliation, kana) VALUES ($1, $2, $3, 'student', $4)`,
			id, id.String()+"@roster.example.invalid", name, kana)
		return id
	}
	admin := person("管理者", "かんりしゃ")
	rep, cook, mgr, seller, lead, plain := person("代表", "だいひょう"), person("調理", "ちょうり"),
		person("食材", "しょくざい"), person("販売", "はんばい"), person("学生", "がくせい"), person("一般", "いっぱん")
	cook2 := person("調理二", "ちょうりに")
	cookApplied := person("申込", "もうしこみ")

	fy := uuid.New()
	mustExec(`INSERT INTO fiscal_year (id, number, name) VALUES ($1, 982, '名簿年度')`, fy)
	orgA, orgB, orgC, orgD := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	mustExec(`INSERT INTO organization (id, name, kind) VALUES ($1, 'A団体', 'club'), ($2, 'B団体', 'club'), ($3, 'C団体', 'club'), ($4, 'D団体', 'club')`,
		orgA, orgB, orgC, orgD)
	pA, pB, pC, pD := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	mustExec(`INSERT INTO participation (id, organization_id, fiscal_year_id, kind, name, status, location, customer_code) VALUES
	  ($1, $2, $5, 'shop', '焼きそば', 'ready', '中庭', 'K-1'),
	  ($3, $4, $5, 'shop', 'たこ焼き', 'preparing', NULL, 'K-2'),
	  ($6, $7, $5, 'shop', '申込店', 'applied', NULL, 'K-3'),
	  ($8, $9, $5, 'exhibit', '展示D', 'ready', '体育館', NULL)`,
		pA, orgA, pB, orgB, fy, pC, orgC, pD, orgD)
	// A: 代表・調理・販売・食材管理と、一般の構成員（名札にも名簿にも入らない）
	// B（準備中）: 調理。C（申込）: 調理（入らない）。D（展示）: 代表（名札には入るが名簿には入らない）
	mustExec(`INSERT INTO membership (id, participation_id, person_id, role) VALUES
	  ($1, $2, $3, 'representative'), ($4, $2, $5, 'representative'), ($6, $2, $7, 'cook'),
	  ($8, $2, $9, 'seller'), ($10, $2, $11, 'ingredient_manager'), ($12, $2, $13, 'member'),
	  ($14, $15, $16, 'cook'), ($17, $18, $19, 'cook'), ($20, $21, $22, 'representative')`,
		uuid.New(), pA, rep, uuid.New(), lead, uuid.New(), cook, uuid.New(), seller, uuid.New(), mgr, uuid.New(), plain,
		uuid.New(), pB, cook2, uuid.New(), pC, cookApplied, uuid.New(), pD, rep)

	runner := tx.NewRunner(pool)
	exports := pg.NewExports(runner)

	// 名札: 全種類では ready の五つの役割（A の五人と D の代表）。模擬店だけなら A の五人
	tags, err := exports.NameTagRows(ctx, fy, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 6 {
		t.Fatalf("name tag rows = %d, want 6: %+v", len(tags), tags)
	}
	for _, r := range tags {
		if r.Role == "member" || r.ParticipationName == "たこ焼き" || r.ParticipationName == "申込店" {
			t.Errorf("name tag row should not be listed: %+v", r)
		}
	}
	shopTags, err := exports.NameTagRows(ctx, fy, "shop")
	if err != nil {
		t.Fatal(err)
	}
	if len(shopTags) != 5 {
		t.Errorf("shop name tag rows = %d, want 5", len(shopTags))
	}

	// 廃止した保健所向けの名簿（health-roster）の行: 取り出しは期限切れ（410）。状態の読み出しは壊れない（13 の廃止の決定）
	legacyID := uuid.New()
	mustExec(`INSERT INTO export_file (id, person_id, kind, params, state, data, created_at, finished_at, expires_at)
VALUES ($1, $2, 'health-roster', '{}'::jsonb, 'done', '\x01'::bytea, $3, $3, $4)`, legacyID, admin, now, now.Add(7*24*time.Hour))
	legacy, err := exports.Export(ctx, legacyID, false)
	if err != nil || legacy.Kind != "health-roster" {
		t.Fatalf("status of a removed export: %+v %v", legacy, err)
	}
	svc := &app.Service{Store: pg.NewStore(runner), Exports: exports, Events: &topicRecorder{}, Now: func() time.Time { return now.Add(time.Hour) }}
	if _, err := svc.ExportContent(ctx, app.Viewer{PersonID: admin}, legacyID); !errors.Is(err, app.ErrExportExpired) {
		t.Fatalf("content of a removed export: %v, want ErrExportExpired", err)
	}
	if _, err := svc.RequestExport(ctx, app.Viewer{PersonID: admin, IsAdmin: true}, app.ExportRequest{Kind: "health-roster", FiscalYearID: fy}); !errors.Is(err, app.ErrExportRequest) {
		t.Errorf("a removed kind was accepted: %v", err)
	}
}
