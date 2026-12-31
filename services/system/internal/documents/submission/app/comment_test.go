package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// memComments はコメントの記憶実装。
type memComments struct{ list []Comment }

func (m *memComments) AddComment(_ context.Context, c Comment) error {
	m.list = append(m.list, c)
	return nil
}
func (m *memComments) Comment(_ context.Context, id uuid.UUID) (Comment, error) {
	for _, c := range m.list {
		if c.ID == id {
			return c, nil
		}
	}
	return Comment{}, domain.ErrNotFound
}
func (m *memComments) Comments(_ context.Context, rev uuid.UUID) ([]Comment, error) {
	var out []Comment
	for _, c := range m.list {
		if c.RevisionID == rev {
			out = append(out, c)
		}
	}
	return out, nil
}
func (m *memComments) ResolveComment(_ context.Context, id uuid.UUID, at time.Time) error {
	for i := range m.list {
		if m.list[i].ID == id {
			m.list[i].ResolvedAt = &at
		}
	}
	return nil
}

// コメントは最新の改訂に付き、返信は親の項目を引き継ぎ、解決は根のコメントだけ（11-FR-40・41）。
func TestCommentsThreadAndResolve(t *testing.T) {
	ctx := context.Background()
	f, _, _ := reviewFixture(t)
	mc := &memComments{}
	f.svc.Comments = mc
	actor := uuid.New()

	root, err := f.svc.AddComment(ctx, actor, f.sub, "/fee", nil, "金額を確認してください")
	if err != nil {
		t.Fatalf("根のコメント: %v", err)
	}
	reply, err := f.svc.AddComment(ctx, actor, f.sub, "", &root, "確認しました")
	if err != nil {
		t.Fatalf("返信: %v", err)
	}
	c, _ := mc.Comment(ctx, reply)
	if c.Pointer != "/fee" || c.ParentID == nil || *c.ParentID != root {
		t.Fatalf("返信が親の項目を引き継いでいない: %+v", c)
	}
	if err := f.svc.Resolve(ctx, reply); !errors.Is(err, domain.ErrCommentResolveReply) {
		t.Fatalf("返信を直接解決できた: %v", err)
	}
	if err := f.svc.Resolve(ctx, root); err != nil {
		t.Fatalf("根を解決できない: %v", err)
	}
	if r, _ := mc.Comment(ctx, root); r.ResolvedAt == nil {
		t.Fatal("解決の時刻が入っていない")
	}
	if _, err := f.svc.AddComment(ctx, actor, f.sub, "/fee", nil, " "); !errors.Is(err, domain.ErrCommentInvalid) {
		t.Fatalf("空のコメントを通した: %v", err)
	}
}

// 改訂が一つだけのとき、前の改訂のコメントは空で返る（エラーにしない）
func TestPreviousCommentsEmptyOnFirstRevision(t *testing.T) {
	ctx := context.Background()
	f, _, _ := reviewFixture(t)
	f.svc.Comments = &memComments{}
	v := Viewer{IsAdmin: true}
	sub, err := f.svc.ReadableSubmission(ctx, v, f.sub)
	if err != nil {
		t.Fatalf("提出: %v", err)
	}
	got, err := f.svc.PreviousCommentViewsOf(ctx, v, sub)
	if err != nil {
		t.Fatalf("前の改訂のコメント: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("前の改訂がないのに返った: %d 件", len(got))
	}
}
