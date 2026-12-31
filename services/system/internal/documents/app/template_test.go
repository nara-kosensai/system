package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/domain"
)

// memTemplateFiles は雛形のファイルの持ち主と検査の状態の記憶実装。
type memTemplateFiles map[uuid.UUID][2]string // 持ち主（文字列）と状態

func (m memTemplateFiles) TemplateFile(_ context.Context, id uuid.UUID) (uuid.UUID, string, bool, error) {
	v, ok := m[id]
	if !ok {
		return uuid.Nil, "", false, nil
	}
	owner, err := uuid.Parse(v[0])
	return owner, v[1], true, err
}

// tplSchema は file 型の項目に雛形を付けた定義を作る（入れ子の項目に置く）。
func tplSchema(fileID string) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"type":"object","properties":{"form":{"type":"object","properties":{"blank":{"type":"string","format":"file-ref","templateFileId":%q}}}}}`, fileID))
}

// 雛形のファイルは、検査を通った・自分の（管理者は誰のでも）ものだけ付けられる（11-FR-06）。
func TestTemplateFileValidation(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	owner := uuid.New()
	other := uuid.New()
	clean, pending, foreign := uuid.New(), uuid.New(), uuid.New()
	files := memTemplateFiles{
		clean:   {owner.String(), "clean"},
		pending: {owner.String(), "pending"},
		foreign: {other.String(), "clean"},
	}
	st := newMemForms()
	svc := &Service{Store: st, Files: files, Now: func() time.Time { return now }}
	me := Actor{PersonID: owner}
	admin := Actor{PersonID: uuid.New(), IsAdmin: true}

	bad := map[string]json.RawMessage{
		"unknown":         tplSchema(uuid.New().String()),
		"pending":         tplSchema(pending.String()),
		"foreign":         tplSchema(foreign.String()),
		"not a uuid":      tplSchema("tpl-1"),
		"not a string":    json.RawMessage(`{"properties":{"a":{"templateFileId":3}}}`),
		"no file service": tplSchema(clean.String()),
	}
	for name, schema := range bad {
		svc2 := svc
		if name == "no file service" {
			svc2 = &Service{Store: st, Now: svc.Now}
		}
		if _, _, err := svc2.CreateTemplate(ctx, me, "誓約書", "", schema); !errors.Is(err, domain.ErrTemplateFile) {
			t.Fatalf("%s: 雛形を通した: %v", name, err)
		}
	}
	// 自分の検査を通ったファイルは通る
	_, v1, err := svc.CreateTemplate(ctx, me, "誓約書", "", tplSchema(clean.String()))
	if err != nil {
		t.Fatalf("自分の雛形: %v", err)
	}
	// 下書きの更新でも同じ検査。他人のものは管理者なら通る
	if err := svc.UpdateDraft(ctx, me, v1, tplSchema(foreign.String())); !errors.Is(err, domain.ErrTemplateFile) {
		t.Fatalf("他人の雛形を下書きに付けた: %v", err)
	}
	if err := svc.UpdateDraft(ctx, admin, v1, tplSchema(foreign.String())); err != nil {
		t.Fatalf("管理者が他人の雛形を付けた: %v", err)
	}
	if err := svc.UpdateDraft(ctx, me, v1, tplSchema(clean.String())); err != nil {
		t.Fatalf("自分の雛形を下書きに付けた: %v", err)
	}
}

// 版の定義に雛形として書かれているファイルだけ、参照として認める（11-FR-06）。
func TestTemplateReferenced(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	owner, tplFile, other := uuid.New(), uuid.New(), uuid.New()
	files := memTemplateFiles{tplFile: {owner.String(), "clean"}}
	st := newMemForms()
	svc := &Service{Store: st, Files: files, Now: func() time.Time { return now }}
	admin := Actor{PersonID: owner, IsAdmin: true}

	_, v1, err := svc.CreateTemplate(ctx, admin, "誓約書", "", tplSchema(tplFile.String()))
	if err != nil {
		t.Fatal(err)
	}
	ok, err := svc.TemplateReferenced(ctx, v1, tplFile)
	if err != nil || !ok {
		t.Fatalf("書かれている雛形: %v %v", ok, err)
	}
	ok, err = svc.TemplateReferenced(ctx, v1, other)
	if err != nil || ok {
		t.Fatalf("書かれていないファイル: %v %v", ok, err)
	}
}
