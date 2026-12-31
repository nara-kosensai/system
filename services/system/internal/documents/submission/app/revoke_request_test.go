package app

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// 承認の取り消しは二人の別の管理者が要る。一人目は依頼だけ残し、二人目の承認で差し戻しになる（11-FR-25）
func TestRevokeApprovalNeedsSecondAdminThroughRequest(t *testing.T) {
	ctx := context.Background()
	f := setup(t, baseRules())
	revID := uuid.New()
	cur := f.store.subs[f.sub]
	cur.Status, cur.Version = domain.StatusApproved, 5
	f.store.subs[f.sub] = cur
	f.store.revs[f.sub] = []Revision{{ID: revID, SubmissionID: f.sub, Number: 1, Data: json.RawMessage(`{"name":"x"}`)}}

	a, b := uuid.New(), uuid.New()
	if _, _, err := f.svc.RequestRevokeApproval(ctx, a, f.sub, "  "); !errors.Is(err, domain.ErrRevokeReasonRequired) {
		t.Fatalf("理由のない依頼を通した: %v", err)
	}
	s, req, err := f.svc.RequestRevokeApproval(ctx, a, f.sub, "金額の誤り")
	if err != nil || req == nil || req.Decision != domain.DecisionRevoke || s.Status != domain.StatusApproved {
		t.Fatalf("一人目の依頼: %+v %+v %v", s, req, err)
	}
	if _, _, err := f.svc.RequestRevokeApproval(ctx, a, f.sub, "金額の誤り"); !errors.Is(err, domain.ErrRevokeApprovers) {
		t.Fatalf("同じ人が二人目になった: %v", err)
	}
	pending, ok, err := f.store.PendingRevoke(ctx, revID)
	if err != nil || !ok || pending.ReviewerID != a {
		t.Fatalf("依頼の記録: %+v %v %v", pending, ok, err)
	}
	s, req, err = f.svc.RequestRevokeApproval(ctx, b, f.sub, "")
	if err != nil || req != nil || s.Status != domain.StatusReturned || s.Reason != "金額の誤り" {
		t.Fatalf("二人目の承認で取り消せなかった: %+v %+v %v", s, req, err)
	}
}

// 承認済みでない提出は取り消しの依頼ができない
func TestRevokeRequestOnlyForApproved(t *testing.T) {
	f := setup(t, baseRules())
	if _, _, err := f.svc.RequestRevokeApproval(context.Background(), uuid.New(), f.sub, "理由"); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("未承認の提出の依頼を通した: %v", err)
	}
}
