package app

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// 団体の構成員は、提出を編集できる状態の間だけ指摘を解決にできる（審査中は止める）。
func TestResolveAsSubmitterOnlyWhileEditable(t *testing.T) {
	ctx := context.Background()
	f := newAccessFixture(t, accessRules())
	member := uuid.New()
	f.members[[2]uuid.UUID{member, f.part}] = []string{"representative"}
	mc := &memComments{}
	f.svc.Comments = mc
	rev := uuid.New()
	f.store.revs[f.sub.ID] = []Revision{{ID: rev, SubmissionID: f.sub.ID, Number: 1}}
	root := Comment{ID: uuid.New(), RevisionID: rev, Pointer: "/fee", AuthorID: uuid.New(), Body: "金額を確認してください"}
	if err := mc.AddComment(ctx, root); err != nil {
		t.Fatal(err)
	}

	sub := f.store.subs[f.sub.ID]
	sub.Status = domain.StatusSubmitted
	f.store.subs[f.sub.ID] = sub
	if err := f.svc.ResolveAs(ctx, Viewer{PersonID: member}, root.ID); err != domain.ErrNotEditable {
		t.Fatalf("審査中に団体が解決: want ErrNotEditable, got %v", err)
	}

	sub.Status = domain.StatusReturned
	f.store.subs[f.sub.ID] = sub
	if err := f.svc.ResolveAs(ctx, Viewer{PersonID: member}, root.ID); err != nil {
		t.Fatalf("差し戻し後に団体が解決: %v", err)
	}
}
