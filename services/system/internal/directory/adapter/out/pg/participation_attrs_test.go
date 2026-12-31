package pg_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/directory/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/directory/app"
	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

func TestParticipationAttrsRoundTripAndVersion(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	y, org, id, dept := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, y); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO organization (id, name, kind) VALUES ($1, '団体', 'class')`, org); err != nil {
		t.Fatal(err)
	}
	if err := s.InsertDepartment(ctx, app.Department{ID: dept, Name: "総務部", Sort: 1}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateParticipation(ctx, app.Participation{ID: id, OrganizationID: org, FiscalYearID: y, Kind: domain.KindShop,
		Name: "店", Participation: domain.Participation{Status: domain.Applied}, Version: 1}); err != nil {
		t.Fatal(err)
	}

	// 作ったばかりは、項目が空で版は 1
	p, err := s.Participation(ctx, id)
	if err != nil || p.Version != 1 || p.Location != "" || p.OwnerDepartmentID != nil || p.CustomerCode != "" || string(p.Extra) != "{}" {
		t.Fatalf("作ったばかりの参加: %+v %v", p, err)
	}

	p.Location = "体育館"
	p.OwnerDepartmentID = &dept
	p.CustomerCode = "C-001"
	p.Extra = json.RawMessage(`{"menu":"焼きそば"}`)
	if err := s.SaveParticipationAttrs(ctx, p, 1, now); err != nil {
		t.Fatal(err)
	}
	got, err := s.Participation(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Location != "体育館" || got.OwnerDepartmentID == nil || *got.OwnerDepartmentID != dept || got.CustomerCode != "C-001" ||
		got.Version != 2 || string(got.Extra) != `{"menu": "焼きそば"}` {
		t.Fatalf("書いたものの読み直し: %+v", got)
	}

	// 古い版では書けず、中身は変わらない（11-FR-20 と同じ形の排他）
	got.Location = "中庭"
	if err := s.SaveParticipationAttrs(ctx, got, 1, now); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("古い版で書いた: %v", err)
	}
	again, _ := s.Participation(ctx, id)
	if again.Location != "体育館" || again.Version != 2 {
		t.Fatalf("衝突のあとの中身: %+v", again)
	}

	// 所管部門を消すと、参加は残り、所管は空になる（部門の削除は ON DELETE SET NULL）
	if _, err := pool.Exec(ctx, `DELETE FROM department WHERE id = $1`, dept); err != nil {
		t.Fatal(err)
	}
	after, err := s.Participation(ctx, id)
	if err != nil || after.OwnerDepartmentID != nil || after.CustomerCode != "C-001" {
		t.Fatalf("部門を消したあと: %+v %v", after, err)
	}
}

func TestExtraSchemaUpsertAndExport(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	y, org, id, dept := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, y); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO organization (id, name, kind) VALUES ($1, '2年1組', 'class')`, org); err != nil {
		t.Fatal(err)
	}
	if err := s.InsertDepartment(ctx, app.Department{ID: dept, Name: "総務部", Sort: 1}); err != nil {
		t.Fatal(err)
	}

	// 定義がなければ ErrNotFound
	if _, err := s.ExtraSchema(ctx, y, domain.KindShop); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("定義がない: %v", err)
	}
	if err := s.SaveExtraSchema(ctx, y, domain.KindShop, app.ExtraDefinition{Schema: json.RawMessage(`{"type":"object"}`), UISchema: json.RawMessage(`{"order":["menu"]}`)}, now); err != nil {
		t.Fatal(err)
	}
	// 上書きは一つの行のまま
	if err := s.SaveExtraSchema(ctx, y, domain.KindShop, app.ExtraDefinition{Schema: json.RawMessage(`{"type":"object","required":["menu"]}`), UISchema: json.RawMessage(`{}`)}, now); err != nil {
		t.Fatal(err)
	}
	def, err := s.ExtraSchema(ctx, y, domain.KindShop)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(def.Schema, &m); err != nil || m["required"] == nil {
		t.Fatalf("上書きした定義: %s %v", def.Schema, err)
	}
	if string(def.UISchema) != `{}` {
		t.Fatalf("上書きした画面の定義: %s", def.UISchema)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM participation_extra_schema WHERE fiscal_year_id = $1`, y).Scan(&n); err != nil || n != 1 {
		t.Fatalf("定義の行数: %d %v", n, err)
	}

	if err := s.CreateParticipation(ctx, app.Participation{ID: id, OrganizationID: org, FiscalYearID: y, Kind: domain.KindShop,
		Name: "焼きそば", Participation: domain.Participation{Status: domain.Applied}, Version: 1}); err != nil {
		t.Fatal(err)
	}
	p, _ := s.Participation(ctx, id)
	p.Location, p.OwnerDepartmentID, p.CustomerCode = "体育館", &dept, "C-777"
	if err := s.SaveParticipationAttrs(ctx, p, 1, now); err != nil {
		t.Fatal(err)
	}

	// CSV の材料: 場所・部門の名前・顧客コード
	rows, err := s.ExportParticipations(ctx, y)
	if err != nil || len(rows) != 1 {
		t.Fatalf("書き出し: %+v %v", rows, err)
	}
	r := rows[0]
	if r.Location != "体育館" || r.OwnerDepartment != "総務部" || r.CustomerCode != "C-777" {
		t.Fatalf("書き出しの項目: %+v", r)
	}
}
