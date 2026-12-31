package app

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/domain"
)

// 様式の型（11-FR-01）と、x-prefill のパスの確かめ（11-FR-03）。保存の段で拒む。
func TestCreateTemplateKindAndPrefillPath(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	st := newMemForms()
	svc := &Service{Store: st, Now: func() time.Time { return now }}

	custom, _, err := svc.CreateTemplate(ctx, testAdmin, "専用の届け", "custom", json.RawMessage(`{"type":"object"}`))
	if err != nil {
		t.Fatalf("custom の作成: %v", err)
	}
	def, _, err := svc.CreateTemplate(ctx, testAdmin, "販売届", "", json.RawMessage(`{"type":"object"}`))
	if err != nil {
		t.Fatalf("既定の型の作成: %v", err)
	}
	kinds := map[uuid.UUID]string{}
	list, err := svc.Templates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range list {
		kinds[it.Template.ID] = it.Template.Kind
	}
	if kinds[custom] != "custom" || kinds[def] != "form" {
		t.Fatalf("型 = %v", kinds)
	}
	if _, _, err := svc.CreateTemplate(ctx, testAdmin, "x", "pdf", json.RawMessage(`{}`)); !errors.Is(err, domain.ErrFormKind) {
		t.Fatalf("未知の型を通した: %v", err)
	}

	// 知らない x-prefill のパスは、作るときも、下書きを直すときも拒む（11-FR-03）
	bad := json.RawMessage(`{"type":"object","properties":{"bank":{"type":"string","x-prefill":"bank.account"}}}`)
	if _, _, err := svc.CreateTemplate(ctx, testAdmin, "口座", "", bad); !errors.Is(err, domain.ErrPrefillPath) {
		t.Fatalf("作るときに知らないパスを通した: %v", err)
	}
	_, v1, err := svc.CreateTemplate(ctx, testAdmin, "書類", "", json.RawMessage(`{"type":"object"}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.UpdateDraft(ctx, testAdmin, v1, bad); !errors.Is(err, domain.ErrPrefillPath) {
		t.Fatalf("下書きで知らないパスを通した: %v", err)
	}
	good := json.RawMessage(`{"type":"object","properties":{"org":{"type":"string","x-prefill":"organization.name"}}}`)
	if err := svc.UpdateDraft(ctx, testAdmin, v1, good); err != nil {
		t.Fatalf("既知のパスを拒んだ: %v", err)
	}
}
