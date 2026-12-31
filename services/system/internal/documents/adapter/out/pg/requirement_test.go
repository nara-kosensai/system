package pg_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/testdb"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/documents/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/documents/app"
	"github.com/fumikun/hr/services/system/internal/documents/domain"
)

// 要件の往復: 作る（対象・締切あり・なし）→ 読む → 公開（11-FR-10）。
func TestRequirementRoundTrip(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	y, tpl, v1 := uuid.New(), uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name) VALUES ($1, 1, '第1回')`, y); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateForm(ctx, app.Template{ID: tpl, Name: "誓約書", CreatedAt: now},
		app.FormVersion{ID: v1, TemplateID: tpl, Number: 1, Schema: json.RawMessage(`{"type":"object"}`)}); err != nil {
		t.Fatal(err)
	}
	if err := s.Publish(ctx, v1, now); err != nil {
		t.Fatal(err)
	}
	due := now.Add(48 * time.Hour)
	r := app.Requirement{ID: uuid.New(), FiscalYearID: y, Name: "誓約", FormVersionID: v1,
		TargetKinds: []string{"shop", "exhibit"}, Required: true, DueAt: &due, Status: "draft", CreatedAt: now}
	if err := s.CreateRequirement(ctx, r); err != nil {
		t.Fatal(err)
	}
	got, err := s.Requirement(ctx, r.ID)
	if err != nil || !slices.Equal(got.TargetKinds, []string{"shop", "exhibit"}) || got.DueAt == nil || !got.DueAt.Equal(due) || got.OpensAt != nil || got.Status != "draft" {
		t.Fatalf("要件の読み: %+v %v", got, err)
	}
	if err := s.PublishRequirement(ctx, r.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Requirement(ctx, r.ID); got.Status != "published" {
		t.Fatalf("公開されない: %s", got.Status)
	}
	// 対象を問わない要件は、対象が空で読める
	r2 := r
	r2.ID, r2.TargetKinds, r2.DueAt = uuid.New(), nil, nil
	if err := s.CreateRequirement(ctx, r2); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Requirement(ctx, r2.ID); len(got.TargetKinds) != 0 || got.DueAt != nil {
		t.Fatalf("対象なしの要件: %+v", got)
	}
	if _, err := s.Requirement(ctx, uuid.New()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("ない要件: %v", err)
	}
}

// 要件の設定の往復（11-FR-10・72・77・79）: 提出できる役割・締切後の扱い・回答の単位・結果の公開を読み書きする。空の設定は既定になる。
func TestRequirementAccessSettingsRoundTrip(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	y, tpl, v1 := uuid.New(), uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO fiscal_year (id, number, name) VALUES ($1, 2, '第2回')`, y); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateForm(ctx, app.Template{ID: tpl, Name: "調査", CreatedAt: now},
		app.FormVersion{ID: v1, TemplateID: tpl, Number: 1, Schema: json.RawMessage(`{"type":"object"}`)}); err != nil {
		t.Fatal(err)
	}
	if err := s.Publish(ctx, v1, now); err != nil {
		t.Fatal(err)
	}
	r := app.Requirement{ID: uuid.New(), FiscalYearID: y, Name: "出演", FormVersionID: v1, Required: false,
		Status: "draft", CreatedAt: now, SubmitterRoles: []string{"cook", "seller"}, LatePolicy: "accept_late",
		ResubmitFromReturnedStage: true, RespondentScope: "member"}
	if err := s.CreateRequirement(ctx, r); err != nil {
		t.Fatal(err)
	}
	got, err := s.Requirement(ctx, r.ID)
	if err != nil || len(got.SubmitterRoles) != 2 || got.SubmitterRoles[0] != "cook" || got.SubmitterRoles[1] != "seller" ||
		got.LatePolicy != "accept_late" || !got.ResubmitFromReturnedStage || got.RespondentScope != "member" {
		t.Fatalf("設定の往復: %+v %v", got, err)
	}
	// 空の設定は既定（代表者・締切後は受け付けない・参加ごと）
	r2 := r
	r2.ID, r2.SubmitterRoles, r2.LatePolicy, r2.RespondentScope = uuid.New(), nil, "", ""
	if err := s.CreateRequirement(ctx, r2); err != nil {
		t.Fatal(err)
	}
	got, err = s.Requirement(ctx, r2.ID)
	if err != nil || len(got.SubmitterRoles) != 1 || got.SubmitterRoles[0] != "representative" ||
		got.LatePolicy != "reject" || got.RespondentScope != "participation" {
		t.Fatalf("既定の設定: %+v %v", got, err)
	}
}
