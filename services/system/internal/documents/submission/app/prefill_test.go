package app

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// memLedger は台帳の値（パス → 値）の記憶実装（11-FR-03）。
type memLedger map[string]string

func (m memLedger) PrefillValues(_ context.Context, _ uuid.UUID) (map[string]string, error) {
	return m, nil
}

// prefillSchema は x-prefill の項目を持つ様式。judge は審査者だけが書ける項目（提出者の下書きには入らない）。
const prefillSchema = `{"type":"object","properties":{
  "org":{"type":"string","x-prefill":"organization.name"},
  "title":{"type":"string","x-prefill":"participation.name"},
  "names":{"type":"string","x-prefill":"members.names"},
  "judge":{"type":"string","x-prefill":"representative.name","x-editableBy":"reviewer"},
  "place":{"type":"string","x-prefill":"participation.location"}}}`

var testLedger = memLedger{
	"organization.name":   "団体A",
	"participation.name":  "模擬店",
	"members.names":       "田中、佐藤",
	"representative.name": "田中",
	// participation.location は空（項目は入らない）
}

func draftOf(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("下書きの JSON: %v", err)
	}
	return m
}

// 下書きを始めるとき（未着手 → 下書き）、台帳の値を x-prefill の項目に入れる。審査者の項目と空の値は入れない（11-FR-03）。
func TestOpenDraftPrefillsFromLedger(t *testing.T) {
	ctx := context.Background()
	r := baseRules()
	r.Schema = json.RawMessage(prefillSchema)
	f := setup(t, r)
	f.svc.Ledger = testLedger
	admin := Viewer{PersonID: f.actor, IsAdmin: true}

	s, err := f.svc.OpenDraft(ctx, admin, f.sub)
	if err != nil {
		t.Fatalf("OpenDraft: %v", err)
	}
	if s.Status != domain.StatusDraft || s.Version != 2 {
		t.Fatalf("開いたあとの提出 = %+v", s)
	}
	m := draftOf(t, s.Draft)
	if m["org"] != "団体A" || m["title"] != "模擬店" || m["names"] != "田中、佐藤" {
		t.Fatalf("台帳の値が入っていない: %v", m)
	}
	if _, ok := m["judge"]; ok {
		t.Fatalf("審査者の項目に値が入った: %v", m)
	}
	if _, ok := m["place"]; ok {
		t.Fatalf("空の値を入れた: %v", m)
	}
	if len(f.rec.events) != 1 || f.rec.events[0].From != domain.StatusNotStarted || f.rec.events[0].To != domain.StatusDraft {
		t.Fatalf("イベント = %+v", f.rec.events)
	}

	// もう下書きなら、何も変えない（版も変わらない）
	again, err := f.svc.OpenDraft(ctx, admin, f.sub)
	if err != nil || again.Version != 2 {
		t.Fatalf("二度目の OpenDraft が変えた: %+v %v", again, err)
	}
}

// 下書きの最初の保存でも、台帳の値を入れる。団体が入れた値（送った項目）は残す。
// 一度下書きになったあとは、団体が消した項目を、台帳の値で埋め直さない。
func TestFirstSaveKeepsSentValuesAndDoesNotRefill(t *testing.T) {
	ctx := context.Background()
	r := baseRules()
	r.Schema = json.RawMessage(prefillSchema)
	f := setup(t, r)
	f.svc.Ledger = testLedger

	s, err := f.svc.SaveDraft(ctx, f.actor, f.sub, 1, json.RawMessage(`{"title":"自分の店"}`), nil)
	if err != nil {
		t.Fatalf("最初の保存: %v", err)
	}
	m := draftOf(t, s.Draft)
	if m["title"] != "自分の店" || m["org"] != "団体A" {
		t.Fatalf("最初の保存の中身 = %v", m)
	}
	s, err = f.svc.SaveDraft(ctx, f.actor, f.sub, s.Version, json.RawMessage(`{"title":"自分の店"}`), nil)
	if err != nil {
		t.Fatalf("二度目の保存: %v", err)
	}
	if _, ok := draftOf(t, s.Draft)["org"]; ok {
		t.Fatalf("消した項目を埋め直した: %v", draftOf(t, s.Draft))
	}
}

// 台帳がなければ（Ledger が nil）、様式の x-prefill は使わず、下書きは団体の入力だけになる。
func TestOpenDraftWithoutLedgerLeavesDraftEmpty(t *testing.T) {
	ctx := context.Background()
	r := baseRules()
	r.Schema = json.RawMessage(prefillSchema)
	f := setup(t, r)
	s, err := f.svc.OpenDraft(ctx, Viewer{PersonID: f.actor, IsAdmin: true}, f.sub)
	if err != nil {
		t.Fatal(err)
	}
	if len(draftOf(t, s.Draft)) != 0 {
		t.Fatalf("台帳なしで値が入った: %s", s.Draft)
	}
}

// 公開していない要件の提出は開けない（見せない）。
func TestOpenDraftUnpublishedIsNotFound(t *testing.T) {
	r := baseRules()
	r.Published = false
	f := setup(t, r)
	if _, err := f.svc.OpenDraft(context.Background(), Viewer{PersonID: f.actor, IsAdmin: true}, f.sub); err == nil {
		t.Fatal("公開していない要件を開けた")
	}
}
