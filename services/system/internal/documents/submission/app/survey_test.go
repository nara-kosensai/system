package app

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// 審査プロセスが0段なら、提出した時点で回答済（承認済と同じ扱い）になる（11-FR-71）。
func TestWithoutStagesIsAnsweredOnSubmit(t *testing.T) {
	ctx := context.Background()
	rules := baseRules()
	f := setup(t, rules)
	if _, err := f.svc.SaveDraft(ctx, f.actor, f.sub, 1, json.RawMessage(`{"name":"模擬店"}`), nil); err != nil {
		t.Fatal(err)
	}
	s, err := f.svc.Submit(ctx, f.actor, f.sub, 2)
	if err != nil || s.Status != domain.StatusApproved || s.DecidedAt == nil {
		t.Fatalf("段のないフォームの提出: %+v %v", s, err)
	}
}

// 審査プロセスがある場合は、提出済のまま（審査へ）。
func TestWithStagesIsNotAutoApproved(t *testing.T) {
	ctx := context.Background()
	rules := baseRules()
	f := setup(t, rules)
	f.store.stages = []Stage{{Position: 1, Role: "department_staff", PassRule: "one"}}
	if _, err := f.svc.SaveDraft(ctx, f.actor, f.sub, 1, json.RawMessage(`{"name":"模擬店"}`), nil); err != nil {
		t.Fatal(err)
	}
	s, err := f.svc.Submit(ctx, f.actor, f.sub, 2)
	if err != nil || s.Status != domain.StatusSubmitted || s.DecidedAt != nil {
		t.Fatalf("段のあるフォームの提出: %+v %v", s, err)
	}
}

// 審査のない回答は締切までに直せ、直すと新しい改訂になる。締切後は直せない（11-FR-73）。
func TestReanswerUntilDue(t *testing.T) {
	ctx := context.Background()
	due := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	rules := baseRules()
	rules.DueAt = &due
	f := setup(t, rules)
	if _, err := f.svc.SaveDraft(ctx, f.actor, f.sub, 1, json.RawMessage(`{"name":"模擬店"}`), nil); err != nil {
		t.Fatal(err)
	}
	s, err := f.svc.Submit(ctx, f.actor, f.sub, 2)
	if err != nil || s.Status != domain.StatusApproved {
		t.Fatalf("最初の回答: %+v %v", s, err)
	}
	s, err = f.svc.SaveDraft(ctx, f.actor, f.sub, s.Version, json.RawMessage(`{"name":"模擬店2"}`), nil)
	if err != nil {
		t.Fatalf("締切前に直せない: %v", err)
	}
	s, err = f.svc.Submit(ctx, f.actor, f.sub, s.Version)
	if err != nil || s.Status != domain.StatusApproved {
		t.Fatalf("直した回答: %+v %v", s, err)
	}
	revs, _ := f.svc.Revisions(ctx, f.sub)
	if len(revs) != 2 || revs[1].Number != 2 {
		t.Fatalf("直すと新しい改訂になっていない: %d", len(revs))
	}
	f.now = due.Add(time.Hour)
	if _, err := f.svc.SaveDraft(ctx, f.actor, f.sub, s.Version, json.RawMessage(`{"name":"遅い"}`), nil); !errors.Is(err, domain.ErrNotEditable) {
		t.Fatalf("締切後に直せた: %v", err)
	}
}

// 審査で承認された提出は、締切の前でも直せない（審査した内容が変わらないように。11-FR-73）。
func TestApprovedByReviewCannotBeReanswered(t *testing.T) {
	if domain.CanReanswer(1, domain.StatusApproved, nil, time.Now()) {
		t.Fatal("審査で承認された提出を直せた")
	}
}
