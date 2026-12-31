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
	"github.com/fumikun/hr/services/system/internal/documents/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/documents/app"
	"github.com/fumikun/hr/services/system/internal/documents/domain"
)

// 様式の版の往復: 作る → 公開 → 最新を読む → 新しい版（11-FR-04）。
func TestFormVersionRoundTrip(t *testing.T) {
	pool := testdb.New(t, true)
	s := pg.NewStore(tx.NewRunner(pool))
	ctx := context.Background()
	tpl, v1 := uuid.New(), uuid.New()
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	if err := s.CreateForm(ctx, app.Template{ID: tpl, Name: "誓約書", CreatedAt: now},
		app.FormVersion{ID: v1, TemplateID: tpl, Number: 1, Schema: json.RawMessage(`{"type":"object"}`)}); err != nil {
		t.Fatal(err)
	}
	if err := s.Publish(ctx, v1, now); err != nil {
		t.Fatal(err)
	}
	got, err := s.Latest(ctx, tpl)
	if err != nil || got.ID != v1 || !got.Published() || got.Number != 1 {
		t.Fatalf("最新の版: %+v %v", got, err)
	}
	v2 := uuid.New()
	if err := s.InsertVersion(ctx, app.FormVersion{ID: v2, TemplateID: tpl, Number: 2, Schema: got.Schema}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSchema(ctx, v2, json.RawMessage(`{"type":"object","title":"改"}`)); err != nil {
		t.Fatal(err)
	}
	dr, err := s.Version(ctx, v2)
	if err != nil || dr.Published() || !sameJSON(dr.Schema, `{"type":"object","title":"改"}`) {
		t.Fatalf("下書きの版: %+v %v", dr, err)
	}
	if _, err := s.Version(ctx, uuid.New()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("ない版: %v", err)
	}
}

// sameJSON は、二つの JSON が同じ内容かを返す（jsonb は空白を整えて返すため、文字列では比べない）。
func sameJSON(got json.RawMessage, want string) bool {
	var a, b any
	if json.Unmarshal(got, &a) != nil || json.Unmarshal([]byte(want), &b) != nil {
		return false
	}
	ga, _ := json.Marshal(a)
	gb, _ := json.Marshal(b)
	return string(ga) == string(gb)
}
