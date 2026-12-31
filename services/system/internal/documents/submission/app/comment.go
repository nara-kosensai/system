package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// Comment はコメント（改訂 × 項目）。ParentID があれば返信。
type Comment struct {
	ID         uuid.UUID
	RevisionID uuid.UUID
	Pointer    string // JSON Pointer。空は全体
	ParentID   *uuid.UUID
	AuthorID   uuid.UUID
	Body       string
	ResolvedAt *time.Time
	CreatedAt  time.Time
	// StageOrd は審査の下書きから公開したコメントの段（審査者の側のコメント。手で書いたものは nil）
	StageOrd *int
	// Segments は部分ごとの書いた人（下書きから公開したもの。ほかは nil）
	Segments []domain.Segment
}

// CommentStore はコメントの保存先。
type CommentStore interface {
	// AddComment はコメントを一つ足す
	AddComment(ctx context.Context, c Comment) error
	// Comment は一つ返す。なければ domain.ErrNotFound
	Comment(ctx context.Context, id uuid.UUID) (Comment, error)
	// Comments は改訂のコメントを作成順に返す
	Comments(ctx context.Context, revisionID uuid.UUID) ([]Comment, error)
	// ResolveComment は根のコメントを解決にする
	ResolveComment(ctx context.Context, id uuid.UUID, at time.Time) error
}

// AddComment は提出の最新の改訂にコメントを付ける（返信なら親の項目を引き継ぐ。11-FR-40・41）。
func (s *Service) AddComment(ctx context.Context, actor, submissionID uuid.UUID, pointer string, parentID *uuid.UUID, body string) (uuid.UUID, error) {
	if err := domain.CheckComment(body, pointer); err != nil {
		return uuid.Nil, err
	}
	revs, err := s.Store.Revisions(ctx, submissionID)
	if err != nil {
		return uuid.Nil, err
	}
	if len(revs) == 0 {
		return uuid.Nil, domain.ErrNotFound
	}
	rev := revs[len(revs)-1]
	if parentID != nil {
		parent, err := s.Comments.Comment(ctx, *parentID)
		if err != nil {
			return uuid.Nil, err
		}
		if parent.RevisionID != rev.ID {
			return uuid.Nil, domain.ErrNotFound
		}
		pointer = parent.Pointer
	}
	c := Comment{ID: uuid.New(), RevisionID: rev.ID, Pointer: pointer, ParentID: parentID,
		AuthorID: actor, Body: body, CreatedAt: s.Now()}
	if err := s.Comments.AddComment(ctx, c); err != nil {
		return uuid.Nil, err
	}
	return c.ID, nil
}

// Resolve は根のコメント（スレッドの最初のコメント）を解決にする（11-FR-41）。
func (s *Service) Resolve(ctx context.Context, commentID uuid.UUID) error {
	c, err := s.Comments.Comment(ctx, commentID)
	if err != nil {
		return err
	}
	if c.ParentID != nil {
		return domain.ErrCommentResolveReply
	}
	if c.ResolvedAt != nil {
		return nil
	}
	return s.Comments.ResolveComment(ctx, commentID, s.Now())
}

// CommentsOf は改訂のコメントを返す。
func (s *Service) CommentsOf(ctx context.Context, revisionID uuid.UUID) ([]Comment, error) {
	return s.Comments.Comments(ctx, revisionID)
}

// ResolveAs は見る人の立場に応じて、根のコメントを解決にする（11-FR-41）。
// 提出を編集できる人（団体の構成員・管理者以外の管理者は除く）は、提出を編集できる状態の間だけ解決にできる。
// 審査する側（編集できない人）の権限は変えない。
func (s *Service) ResolveAs(ctx context.Context, v Viewer, commentID uuid.UUID) error {
	subID, err := s.SubmissionOfComment(ctx, commentID)
	if err != nil {
		return err
	}
	sub, err := s.Store.Get(ctx, subID)
	if err != nil {
		return err
	}
	canRead, canEdit, err := s.Access(ctx, v, sub)
	if err != nil {
		return err
	}
	if !canRead {
		return domain.ErrNotFound
	}
	if canEdit && !v.IsAdmin && !domain.CanEdit(sub.Status) {
		return domain.ErrNotEditable
	}
	return s.Resolve(ctx, commentID)
}
