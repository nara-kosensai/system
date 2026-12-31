package app

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// attrsFixture は年度と団体と、その年度の参加を一つ作る
func attrsFixture(t *testing.T, kind domain.Kind) (*Service, *memStore, uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	st := newMem()
	svc := &Service{Store: st, Now: time.Now}
	y, org := uuid.New(), uuid.New()
	st.years[y], st.orgs[org] = true, true
	id, err := svc.CreateParticipation(ctx, org, y, kind, "企画")
	if err != nil {
		t.Fatal(err)
	}
	return svc, st, id, y
}

func strp(s string) *string { return &s }

func TestCustomerCodeOnlyForShop(t *testing.T) {
	ctx := context.Background()
	svc, _, shop, _ := attrsFixture(t, domain.KindShop)
	p, err := svc.UpdateParticipation(ctx, shop, 1, ParticipationPatch{CustomerCode: strp(" C-001 ")})
	if err != nil {
		t.Fatal(err)
	}
	if p.CustomerCode != "C-001" || p.Version != 2 {
		t.Fatalf("模擬店の顧客コードと版: %+v", p)
	}

	svc2, _, exh, _ := attrsFixture(t, domain.KindExhibit)
	if _, err := svc2.UpdateParticipation(ctx, exh, 1, ParticipationPatch{CustomerCode: strp("C-002")}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("展示に顧客コード: %v", err)
	}
	// 空にするのは、どの種類でもよい
	if _, err := svc2.UpdateParticipation(ctx, exh, 1, ParticipationPatch{CustomerCode: strp("  ")}); err != nil {
		t.Fatalf("展示の空の顧客コード: %v", err)
	}
}

func TestParticipationUpdateTrimsAndRejectsEmptyName(t *testing.T) {
	ctx := context.Background()
	svc, st, id, _ := attrsFixture(t, domain.KindStage)
	p, err := svc.UpdateParticipation(ctx, id, 1, ParticipationPatch{Name: strp(" 新企画 "), Location: strp(" 体育館 ")})
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "新企画" || p.Location != "体育館" || st.parts[id].Location != "体育館" {
		t.Fatalf("更新の中身: %+v", p)
	}
	if _, err := svc.UpdateParticipation(ctx, id, 2, ParticipationPatch{Name: strp("  ")}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("空の名称: %v", err)
	}
}

func TestParticipationUpdateVersionConflict(t *testing.T) {
	ctx := context.Background()
	svc, st, id, _ := attrsFixture(t, domain.KindExhibit)
	if _, err := svc.UpdateParticipation(ctx, id, 1, ParticipationPatch{Location: strp("A")}); err != nil {
		t.Fatal(err)
	}
	// 古い版（1）で書こうとすると衝突し、中身は変わらない
	if _, err := svc.UpdateParticipation(ctx, id, 1, ParticipationPatch{Location: strp("B")}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("古い版: %v", err)
	}
	if st.parts[id].Location != "A" || st.parts[id].Version != 2 {
		t.Fatalf("衝突のあとの状態: %+v", st.parts[id])
	}
}

func TestOwnerDepartmentMustExist(t *testing.T) {
	ctx := context.Background()
	svc, _, id, _ := attrsFixture(t, domain.KindExhibit)
	dept := uuid.New()
	// 部門がないときは、所管にできない（Depts を入れたとき）
	svc.Depts = &deptStub{known: map[uuid.UUID]bool{}}
	if _, err := svc.UpdateParticipation(ctx, id, 1, ParticipationPatch{OwnerDepartmentID: &dept}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("存在しない部門: %v", err)
	}
	svc.Depts = &deptStub{known: map[uuid.UUID]bool{dept: true}}
	p, err := svc.UpdateParticipation(ctx, id, 1, ParticipationPatch{OwnerDepartmentID: &dept})
	if err != nil || p.OwnerDepartmentID == nil || *p.OwnerDepartmentID != dept {
		t.Fatalf("所管部門: %v %+v", err, p)
	}
}

func TestExtraIsValidatedAgainstYearSchema(t *testing.T) {
	ctx := context.Background()
	svc, _, id, y := attrsFixture(t, domain.KindStage)
	// 定義がなければ、オブジェクトなら何でも受ける
	if _, err := svc.UpdateParticipation(ctx, id, 1, ParticipationPatch{Extra: json.RawMessage(`{"any":1}`)}); err != nil {
		t.Fatalf("定義なし: %v", err)
	}
	// 配列は受けない
	if _, err := svc.UpdateParticipation(ctx, id, 2, ParticipationPatch{Extra: json.RawMessage(`[1]`)}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("配列: %v", err)
	}

	schema := json.RawMessage(`{"type":"object","properties":{"music":{"type":"string"},"minutes":{"type":"integer","minimum":1}},"required":["minutes"]}`)
	if err := svc.SetExtraSchema(ctx, y, domain.KindStage, extraDef(string(schema))); err != nil {
		t.Fatal(err)
	}
	_, err := svc.UpdateParticipation(ctx, id, 2, ParticipationPatch{Extra: json.RawMessage(`{"minutes":0,"music":5}`)})
	var ee *ExtraError
	if !errors.As(err, &ee) {
		t.Fatalf("定義に合わない追加項目: %v", err)
	}
	pointers := map[string]bool{}
	for _, f := range ee.Fields {
		pointers[f.Pointer] = true
	}
	if !pointers["/minutes"] || !pointers["/music"] {
		t.Fatalf("項目の場所: %+v", ee.Fields)
	}
	if got, ok := ExtraErrorOf(err); !ok || got != ee {
		t.Fatalf("ExtraErrorOf: %v", ok)
	}
	p, err := svc.UpdateParticipation(ctx, id, 2, ParticipationPatch{Extra: json.RawMessage(`{"minutes":12,"music":"ジャズ"}`)})
	if err != nil || p.Version != 3 {
		t.Fatalf("定義に合う追加項目: %v %+v", err, p)
	}
	// 他の年度の定義は効かない
	got, err := svc.GetExtraSchema(ctx, uuid.New(), domain.KindStage)
	if err != nil || string(got.Schema) != "{}" {
		t.Fatalf("定義がないときは {}: %s %v", got.Schema, err)
	}
}

func TestSetExtraSchemaRejectsInvalidSchema(t *testing.T) {
	ctx := context.Background()
	svc, _, _, y := attrsFixture(t, domain.KindShop)
	for _, bad := range []string{`not json`, `[1]`, `{"type":"nonsense"}`} {
		if err := svc.SetExtraSchema(ctx, y, domain.KindShop, extraDef(bad)); !errors.Is(err, domain.ErrInvalidSchema) {
			t.Fatalf("%s: %v", bad, err)
		}
	}
	if err := svc.SetExtraSchema(ctx, uuid.New(), domain.KindShop, extraDef(`{}`)); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("年度がない: %v", err)
	}
	if err := svc.SetExtraSchema(ctx, y, domain.KindShop, extraDef(`{"type":"object"}`)); err != nil {
		t.Fatal(err)
	}
	got, err := svc.GetExtraSchema(ctx, y, domain.KindShop)
	if err != nil || string(got.Schema) != `{"type":"object"}` {
		t.Fatalf("定義の読み直し: %s %v", got.Schema, err)
	}
}

func TestCopyKeepsAttributesButNotCustomerCode(t *testing.T) {
	ctx := context.Background()
	svc, st, src, y1 := attrsFixture(t, domain.KindShop)
	y2 := uuid.New()
	st.years[y2] = true
	dept := uuid.New()
	if _, err := svc.UpdateParticipation(ctx, src, 1, ParticipationPatch{Location: strp("中庭"), OwnerDepartmentID: &dept,
		CustomerCode: strp("C-009"), Extra: json.RawMessage(`{"menu":"焼きそば"}`)}); err != nil {
		t.Fatal(err)
	}
	dst, err := svc.CopyParticipation(ctx, src, y2)
	if err != nil {
		t.Fatal(err)
	}
	got := st.parts[dst]
	if got.Location != "中庭" || got.OwnerDepartmentID == nil || *got.OwnerDepartmentID != dept || string(got.Extra) != `{"menu":"焼きそば"}` {
		t.Fatalf("複製の項目: %+v", got)
	}
	if got.CustomerCode != "" || got.Version != 1 || got.FiscalYearID != y2 || y1 == y2 {
		t.Fatalf("複製の顧客コード・版: %+v", got)
	}
}

// deptStub は部門の有無だけを返す試験用の店
type deptStub struct{ known map[uuid.UUID]bool }

func (d *deptStub) FiscalYearExists(context.Context, uuid.UUID) (bool, error) { return true, nil }
func (d *deptStub) InsertDepartment(context.Context, Department) error        { return nil }
func (d *deptStub) Department(_ context.Context, id uuid.UUID) (*Department, error) {
	if !d.known[id] {
		return nil, domain.ErrNotFound
	}
	return &Department{ID: id}, nil
}
func (d *deptStub) Departments(context.Context, uuid.UUID) ([]Department, error) { return nil, nil }
func (d *deptStub) SetDepartmentEdition(context.Context, uuid.UUID, uuid.UUID, bool) error {
	return nil
}
func (d *deptStub) IsDepartmentActive(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return true, nil
}
func (d *deptStub) InsertStaff(context.Context, StaffAssignment) error { return nil }
func (d *deptStub) DeleteStaff(context.Context, uuid.UUID) (uuid.UUID, bool, error) {
	return uuid.Nil, false, nil
}
func (d *deptStub) StaffOf(context.Context, uuid.UUID, *uuid.UUID) ([]StaffAssignment, error) {
	return nil, nil
}
func (d *deptStub) StaffForRollover(context.Context, uuid.UUID, uuid.UUID) ([]RolloverRow, error) {
	return nil, nil
}
func (d *deptStub) CopyStaffIfAbsent(context.Context, StaffAssignment) (bool, error) {
	return false, nil
}

// extraDef は項目の定義だけを持つ追加項目の定義（画面は {}）
func extraDef(schema string) ExtraDefinition {
	return ExtraDefinition{Schema: json.RawMessage(schema), UISchema: json.RawMessage("{}")}
}
