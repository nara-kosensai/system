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

// extraFixture は追加項目の定義を入れた参加を作る（定義は、委員会だけが書ける項目 review と、代表者が書く項目 name を持つ）
func extraFixture(t *testing.T) (*Service, *memStore, *recordingEvents, uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	st := newMem()
	ev := &recordingEvents{}
	svc := &Service{Store: st, Now: time.Now, Events: ev}
	y, org := uuid.New(), uuid.New()
	st.years[y], st.orgs[org] = true, true
	id, err := svc.CreateParticipation(ctx, org, y, domain.KindExhibit, "展示")
	if err != nil {
		t.Fatal(err)
	}
	schema := `{"type":"object","properties":{
		"name":{"type":"string"},
		"count":{"type":"integer","minimum":1},
		"review":{"type":"string","x-editableBy":"reviewer"}},
		"required":["name","review"]}`
	if err := svc.SetExtraSchema(ctx, y, domain.KindExhibit, extraDef(schema)); err != nil {
		t.Fatal(err)
	}
	return svc, st, ev, id, y
}

// 代表者は委員会だけの項目を変えられず、今の値を残す。書きかけ（委員会だけの項目がない）でも保存できる
func TestRepresentativeCannotChangeReviewerField(t *testing.T) {
	ctx := context.Background()
	svc, _, _, id, _ := extraFixture(t)
	// 委員会が先に書く
	if _, _, err := svc.SaveParticipationExtra(ctx, id, 1, json.RawMessage(`{"name":"A","review":"承認"}`), true); err != nil {
		t.Fatalf("委員会の保存: %v", err)
	}
	// 代表者が変えようとしても、review は「承認」のまま。送られた値は無視される
	p, keys, err := svc.SaveParticipationExtra(ctx, id, 2, json.RawMessage(`{"name":"B","review":"却下"}`), false)
	if err != nil {
		t.Fatalf("代表者の保存: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(p.Extra, &got); err != nil {
		t.Fatal(err)
	}
	if got["review"] != "承認" || got["name"] != "B" {
		t.Fatalf("委員会の項目が変わった、または代表者の項目が入らない: %v", got)
	}
	if p.Version != 3 || len(keys) != 3 {
		t.Fatalf("版と項目の名前: %d %v", p.Version, keys)
	}
}

// 代表者が委員会の項目を入れていないとき（required から外して）保存できる。委員会は required を全部外して保存できる
func TestRequiredRelaxedBySide(t *testing.T) {
	ctx := context.Background()
	svc, _, _, id, _ := extraFixture(t)
	// 代表者: review がなくても name だけで保存できる
	if _, _, err := svc.SaveParticipationExtra(ctx, id, 1, json.RawMessage(`{"name":"A"}`), false); err != nil {
		t.Fatalf("代表者（委員会の項目なし）: %v", err)
	}
	// 委員会: name がなくても保存できる（required は全部外す）
	if _, _, err := svc.SaveParticipationExtra(ctx, id, 2, json.RawMessage(`{"review":"承認"}`), true); err != nil {
		t.Fatalf("委員会（書きかけ）: %v", err)
	}
	// 代表者は、必要な name がなければ（required は name だけ残る）保存できない
	_, _, err := svc.SaveParticipationExtra(ctx, id, 3, json.RawMessage(`{"count":2}`), false)
	var ee *ExtraError
	if !errors.As(err, &ee) {
		t.Fatalf("代表者の name の欠け: %v", err)
	}
}

// 定義が変わって、委員会だけの項目の古い値が合わなくなっても、代表者は自分の項目を保存できる（古い値は残る）
func TestStaleReviewerValueDoesNotBlockRepresentative(t *testing.T) {
	ctx := context.Background()
	svc, _, _, id, y := extraFixture(t)
	if _, _, err := svc.SaveParticipationExtra(ctx, id, 1, json.RawMessage(`{"name":"A","review":"承認"}`), true); err != nil {
		t.Fatal(err)
	}
	schema := `{"type":"object","properties":{"name":{"type":"string"},"review":{"type":"boolean","x-editableBy":"reviewer"}},"required":["name"]}`
	if err := svc.SetExtraSchema(ctx, y, domain.KindExhibit, extraDef(schema)); err != nil {
		t.Fatal(err)
	}
	p, _, err := svc.SaveParticipationExtra(ctx, id, 2, json.RawMessage(`{"name":"B"}`), false)
	if err != nil {
		t.Fatalf("代表者の保存が止まった: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(p.Extra, &got); err != nil || got["review"] != "承認" || got["name"] != "B" {
		t.Fatalf("答え: %v %v", got, err)
	}
}

// 版が違えば ErrConflict。定義に合わない値は ExtraError（項目ごとの場所）。定義にない項目は捨てる
func TestSaveExtraVersionAndValidation(t *testing.T) {
	ctx := context.Background()
	svc, _, _, id, _ := extraFixture(t)
	if _, _, err := svc.SaveParticipationExtra(ctx, id, 2, json.RawMessage(`{"name":"A"}`), false); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("版の衝突: %v", err)
	}
	_, _, err := svc.SaveParticipationExtra(ctx, id, 1, json.RawMessage(`{"name":"A","count":0}`), false)
	ee, ok := ExtraErrorOf(err)
	if !ok {
		t.Fatalf("合わない値: %v", err)
	}
	if len(ee.Fields) == 0 || ee.Fields[0].Pointer != "/count" {
		t.Fatalf("項目の場所: %+v", ee.Fields)
	}
	p, _, err := svc.SaveParticipationExtra(ctx, id, 1, json.RawMessage(`{"name":"A","unknown":"x"}`), false)
	if err != nil {
		t.Fatal(err)
	}
	if string(p.Extra) != `{"name":"A"}` {
		t.Fatalf("定義にない項目は捨てる: %s", p.Extra)
	}
	if _, _, err := svc.SaveParticipationExtra(ctx, id, 2, json.RawMessage(`[1]`), false); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("配列: %v", err)
	}
}

// 保存は、提出の追従のイベントを出す（同じトランザクション）
func TestSaveExtraPublishesEvent(t *testing.T) {
	ctx := context.Background()
	svc, _, ev, id, _ := extraFixture(t)
	ev.topics = nil
	if _, _, err := svc.SaveParticipationExtra(ctx, id, 1, json.RawMessage(`{"name":"A"}`), false); err != nil {
		t.Fatal(err)
	}
	if len(ev.topics) != 1 || ev.topics[0] != TopicParticipationExtraChanged {
		t.Fatalf("イベント: %v", ev.topics)
	}
	// PATCH で追加項目を変えたときも出す（変えないときは出さない）
	ev.topics = nil
	if _, err := svc.UpdateParticipation(ctx, id, 2, ParticipationPatch{Name: strp("名前だけ")}); err != nil {
		t.Fatal(err)
	}
	if len(ev.topics) != 0 {
		t.Fatalf("追加項目を変えないのにイベント: %v", ev.topics)
	}
	if _, err := svc.UpdateParticipation(ctx, id, 3, ParticipationPatch{Extra: json.RawMessage(`{"name":"C","review":"承認"}`)}); err != nil {
		t.Fatal(err)
	}
	if len(ev.topics) != 1 || ev.topics[0] != TopicParticipationExtraChanged {
		t.Fatalf("PATCH のイベント: %v", ev.topics)
	}
}

// ファイルの項目（format: file-ref）は、定義では受けない。画面の定義はオブジェクトでなければならない
func TestSetExtraSchemaRejectsFileItemAndNonObjectUI(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _, y := extraFixture(t)
	bad := []ExtraDefinition{
		extraDef(`{"type":"object","properties":{"photo":{"type":"string","format":"file-ref"}}}`),
		extraDef(`{"type":"object","properties":{"list":{"type":"array","items":{"type":"string","format":"file-ref"}}}}`),
		{Schema: json.RawMessage(`{"type":"object"}`), UISchema: json.RawMessage(`[]`)},
		{Schema: json.RawMessage(`{"type":"object"}`), UISchema: json.RawMessage(`null`)},
	}
	for _, d := range bad {
		if err := svc.SetExtraSchema(ctx, y, domain.KindExhibit, d); !errors.Is(err, domain.ErrInvalidSchema) {
			t.Fatalf("%s / %s: %v", d.Schema, d.UISchema, err)
		}
	}
	// 画面の定義は、どの項目を並べるかなどの自由なオブジェクト
	ok := ExtraDefinition{Schema: json.RawMessage(`{"type":"object"}`), UISchema: json.RawMessage(`{"order":["name"]}`)}
	if err := svc.SetExtraSchema(ctx, y, domain.KindExhibit, ok); err != nil {
		t.Fatal(err)
	}
	got, err := svc.GetExtraSchema(ctx, y, domain.KindExhibit)
	if err != nil || string(got.UISchema) != `{"order":["name"]}` {
		t.Fatalf("画面の定義の読み直し: %s %v", got.UISchema, err)
	}
}
