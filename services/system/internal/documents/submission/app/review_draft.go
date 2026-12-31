package app

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// 下書きの種類（11-FR-37）。comment は公開するとコメントになり、reason は差し戻し・却下の理由（段に一つ）。
const (
	DraftComment = "comment"
	DraftReason  = "reason"
)

// ReviewDraft は審査の下書き（改訂 × 段ごと。今の段の担当で共有する。11-FR-37〜39）。
// Segments は部分ごとの書いた人（つなぐと Body になる）。Editors は編集した人（新しい順。消しただけの人も残す）。
type ReviewDraft struct {
	ID           uuid.UUID
	SubmissionID uuid.UUID
	RevisionID   uuid.UUID
	StageOrd     int
	Kind         string
	Pointer      string
	ParentID     *uuid.UUID
	Body         string
	Segments     []domain.Segment
	Editors      []DraftEditor
	Version      int
	CreatedBy    uuid.UUID
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// DraftEditor は下書きを編集した人（最後に編集した時刻つき）。
type DraftEditor struct {
	PersonID uuid.UUID
	At       time.Time
}

// ReviewDraftStore は審査の下書きの保存先。
type ReviewDraftStore interface {
	// AddDraft は下書きを一つ足す。段に reason が既にあれば domain.ErrConflict
	AddDraft(ctx context.Context, d ReviewDraft) error
	// Draft は下書きを一つ返す。なければ domain.ErrNotFound
	Draft(ctx context.Context, id uuid.UUID) (ReviewDraft, error)
	// Drafts は改訂・段の下書きを作った順に返す
	Drafts(ctx context.Context, revisionID uuid.UUID, stageOrd int) ([]ReviewDraft, error)
	// UpdateDraft は版が expectedVersion のときだけ書き換える。違えば domain.ErrConflict
	UpdateDraft(ctx context.Context, d ReviewDraft, expectedVersion int) error
	// DeleteDraft は版が expectedVersion のときだけ消す。違えば domain.ErrConflict
	DeleteDraft(ctx context.Context, id uuid.UUID, expectedVersion int) error
	// DeleteDrafts は改訂・段の下書きを全部消す
	DeleteDrafts(ctx context.Context, revisionID uuid.UUID, stageOrd int) error
	// LockStage は提出の行を行ロック（FOR UPDATE）して、今の状態と段の順番を返す。なければ domain.ErrNotFound
	LockStage(ctx context.Context, submissionID uuid.UUID) (status string, stage int, err error)
}

// SegmentView は部分ごとの書いた人（見る人から見た形。名前つき）。
type SegmentView struct {
	PersonID uuid.UUID
	Name     string
	Mine     bool
	Text     string
}

// EditorView は編集した人（名前つき）。
type EditorView struct {
	PersonID uuid.UUID
	Name     string
	Mine     bool
	At       time.Time
}

// ReviewDraftView は下書きの見る人から見た形。
type ReviewDraftView struct {
	ID        uuid.UUID
	Kind      string
	Pointer   string
	ParentID  *uuid.UUID
	Body      string
	Version   int
	Segments  []SegmentView
	Editors   []EditorView
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ReviewDraftList は今の段の下書きの一覧。CanEdit は見る人が今の段の担当で、審査中のとき。
type ReviewDraftList struct {
	CanEdit       bool
	StagePosition int
	Items         []ReviewDraftView
}

// ReviewDraftInput は下書きの新規の入力。
type ReviewDraftInput struct {
	Kind     string
	Pointer  string
	ParentID *uuid.UUID
	Body     string
}

// ListReviewDrafts は今の段の下書きを返す（今の段の担当と管理者だけ。ほかは domain.ErrNotFound。11-FR-37）。
func (s *Service) ListReviewDrafts(ctx context.Context, v Viewer, submissionID uuid.UUID) (ReviewDraftList, error) {
	var out ReviewDraftList
	err := tx.Bypass(ctx, func(ctx context.Context) error {
		sub, err := s.Store.Get(ctx, submissionID)
		if err != nil {
			return err
		}
		stages, err := s.Store.Stages(ctx, sub.RequirementID)
		if err != nil {
			return err
		}
		cur := s.firstStage(sub, stages)
		stage, ok := StageOf(stages, cur)
		if !ok {
			return domain.ErrNotFound
		}
		err = s.checkReviewer(ctx, v.PersonID, sub.ParticipationID, stage)
		if err != nil && !errors.Is(err, domain.ErrReviewNotAllowed) {
			return err
		}
		assignee := err == nil
		if !v.IsAdmin && !assignee {
			return domain.ErrNotFound
		}
		out = ReviewDraftList{CanEdit: assignee && sub.Status == domain.StatusReviewing, StagePosition: stage.Position,
			Items: []ReviewDraftView{}}
		revs, err := s.Store.Revisions(ctx, sub.ID)
		if err != nil || len(revs) == 0 {
			return err
		}
		drafts, err := s.ReviewDrafts.Drafts(ctx, revs[len(revs)-1].ID, stage.Position)
		if err != nil {
			return err
		}
		out.Items, err = s.draftViews(ctx, v.PersonID, drafts)
		return err
	})
	return out, err
}

// CreateReviewDraft は今の段の下書きを足す（今の段の担当・審査中だけ）。
func (s *Service) CreateReviewDraft(ctx context.Context, actor, submissionID uuid.UUID, in ReviewDraftInput) (ReviewDraftView, error) {
	if err := checkDraftInput(in); err != nil {
		return ReviewDraftView{}, err
	}
	var out ReviewDraft
	err := tx.Bypass(ctx, func(ctx context.Context) error {
		return s.Store.InTx(ctx, func(ctx context.Context) error {
			_, stage, rev, err := s.reviewWriter(ctx, actor, submissionID)
			if err != nil {
				return err
			}
			pointer := in.Pointer
			var parent *uuid.UUID
			if in.Kind == DraftComment && in.ParentID != nil {
				p, err := s.Comments.Comment(ctx, *in.ParentID)
				if err != nil {
					return err
				}
				if p.RevisionID != rev.ID {
					return domain.ErrNotFound
				}
				if p.ParentID != nil {
					return domain.ErrCommentInvalid
				}
				pointer = p.Pointer
				parent = in.ParentID
			}
			now := s.Now()
			out = ReviewDraft{ID: uuid.New(), SubmissionID: submissionID, RevisionID: rev.ID, StageOrd: stage.Position,
				Kind: in.Kind, Pointer: pointer, ParentID: parent, Body: in.Body,
				Segments: domain.Attribute(nil, in.Body, actor), Editors: []DraftEditor{{PersonID: actor, At: now}},
				Version: 1, CreatedBy: actor, CreatedAt: now, UpdatedAt: now}
			return s.ReviewDrafts.AddDraft(ctx, out)
		})
	})
	if err != nil {
		return ReviewDraftView{}, err
	}
	return s.oneDraftView(ctx, actor, out)
}

// checkDraftInput は下書きの入力を確かめる。reason は項目も返信もない。
func checkDraftInput(in ReviewDraftInput) error {
	switch in.Kind {
	case DraftComment:
		// 返信の項目の場所は親から引き継ぐので、送られた項目の場所は見ない（CreateReviewDraft）
		if in.ParentID != nil {
			return domain.CheckComment(in.Body, "")
		}
		if err := domain.CheckComment(in.Body, in.Pointer); err != nil {
			return err
		}
	case DraftReason:
		if in.Pointer != "" || in.ParentID != nil {
			return domain.ErrCommentInvalid
		}
		return domain.CheckComment(in.Body, "")
	default:
		return domain.ErrDecisionInvalid
	}
	return nil
}

// UpdateReviewDraft は下書きの本文を書き換える（今の段の担当・審査中。版が違えば domain.ErrConflict）。
// 本文が変わらないときは何も書かず、今の下書きを返す。
func (s *Service) UpdateReviewDraft(ctx context.Context, actor, id uuid.UUID, expectedVersion int, body string) (ReviewDraftView, error) {
	if err := domain.CheckComment(body, ""); err != nil {
		return ReviewDraftView{}, err
	}
	var out ReviewDraft
	err := tx.Bypass(ctx, func(ctx context.Context) error {
		return s.Store.InTx(ctx, func(ctx context.Context) error {
			d, err := s.ReviewDrafts.Draft(ctx, id)
			if err != nil {
				return err
			}
			if _, stage, rev, err := s.reviewWriter(ctx, actor, d.SubmissionID); err != nil {
				return err
			} else if rev.ID != d.RevisionID || stage.Position != d.StageOrd {
				// 下書きが前の改訂・前の段のもの（段の終わりで消えるはず）
				return domain.ErrNotFound
			}
			if d.Version != expectedVersion {
				return domain.ErrConflict
			}
			if d.Body == body {
				out = d
				return nil
			}
			now := s.Now()
			next := d
			next.Body = body
			next.Segments = domain.Attribute(d.Segments, body, actor)
			next.Editors = touchEditor(d.Editors, actor, now)
			next.Version = d.Version + 1
			next.UpdatedAt = now
			if err := s.ReviewDrafts.UpdateDraft(ctx, next, expectedVersion); err != nil {
				return err
			}
			out = next
			return nil
		})
	})
	if err != nil {
		return ReviewDraftView{}, err
	}
	return s.oneDraftView(ctx, actor, out)
}

// DeleteReviewDraft は下書きを消す（今の段の担当・審査中。版が違えば domain.ErrConflict）。
func (s *Service) DeleteReviewDraft(ctx context.Context, actor, id uuid.UUID, expectedVersion int) error {
	return tx.Bypass(ctx, func(ctx context.Context) error {
		return s.Store.InTx(ctx, func(ctx context.Context) error {
			d, err := s.draftForWrite(ctx, actor, id)
			if err != nil {
				return err
			}
			if d.Version != expectedVersion {
				return domain.ErrConflict
			}
			return s.ReviewDrafts.DeleteDraft(ctx, id, expectedVersion)
		})
	})
}

// PublishReviewDraft は下書きのコメントを、判断を待たずに公開する（コメントだけ。版が違えば domain.ErrConflict）。
// 公開は、下書きを消せたときだけ行う（同じ下書きを二度公開しない）。
func (s *Service) PublishReviewDraft(ctx context.Context, actor, id uuid.UUID, expectedVersion int) error {
	return tx.Bypass(ctx, func(ctx context.Context) error {
		return s.Store.InTx(ctx, func(ctx context.Context) error {
			d, err := s.draftForWrite(ctx, actor, id)
			if err != nil {
				return err
			}
			if d.Kind != DraftComment {
				return domain.ErrCommentInvalid
			}
			if d.Version != expectedVersion {
				return domain.ErrConflict
			}
			if err := s.ReviewDrafts.DeleteDraft(ctx, id, expectedVersion); err != nil {
				return err
			}
			return s.Comments.AddComment(ctx, draftComment(d, s.Now(), 0))
		})
	})
}

// draftForWrite は書き換え・消す・公開の前に、下書きを読んで今の段の担当かを確かめる（下書きが今の改訂・段のものか）。
func (s *Service) draftForWrite(ctx context.Context, actor, id uuid.UUID) (ReviewDraft, error) {
	d, err := s.ReviewDrafts.Draft(ctx, id)
	if err != nil {
		return ReviewDraft{}, err
	}
	_, stage, rev, err := s.reviewWriter(ctx, actor, d.SubmissionID)
	if err != nil {
		return ReviewDraft{}, err
	}
	if rev.ID != d.RevisionID || stage.Position != d.StageOrd {
		return ReviewDraft{}, domain.ErrNotFound
	}
	return d, nil
}

// reviewWriter は下書きを書く前に、提出の行を固めて、審査中の今の段と、その段の担当かを確かめる。
// 段の終わりと競合しないよう、同じトランザクションの中で読む。今の段の担当でなければ domain.ErrNotFound（存在を隠す）。
func (s *Service) reviewWriter(ctx context.Context, actor, submissionID uuid.UUID) (Submission, Stage, Revision, error) {
	status, stageOrd, err := s.ReviewDrafts.LockStage(ctx, submissionID)
	if err != nil {
		return Submission{}, Stage{}, Revision{}, err
	}
	sub, err := s.Store.Get(ctx, submissionID)
	if err != nil {
		return Submission{}, Stage{}, Revision{}, err
	}
	stages, err := s.Store.Stages(ctx, sub.RequirementID)
	if err != nil {
		return Submission{}, Stage{}, Revision{}, err
	}
	stage, ok := StageOf(stages, max(stageOrd, 1))
	if !ok {
		return Submission{}, Stage{}, Revision{}, domain.ErrNotFound
	}
	revs, err := s.Store.Revisions(ctx, submissionID)
	if err != nil {
		return Submission{}, Stage{}, Revision{}, err
	}
	if len(revs) == 0 {
		return Submission{}, Stage{}, Revision{}, domain.ErrNotFound
	}
	if err := s.checkReviewer(ctx, actor, sub.ParticipationID, stage); err != nil {
		if errors.Is(err, domain.ErrReviewNotAllowed) {
			return Submission{}, Stage{}, Revision{}, domain.ErrNotFound
		}
		return Submission{}, Stage{}, Revision{}, err
	}
	// 状態は担当と確かめた後に返す（担当でない人に、提出があることも状態も知らせない）
	if status != domain.StatusReviewing {
		return Submission{}, Stage{}, Revision{}, domain.ErrNotReviewing
	}
	return sub, stage, revs[len(revs)-1], nil
}

// closeStageDrafts は段が終わるとき（承認で通った・差し戻し・却下）、その段の comment の下書きを作った順にコメントとして公開し、
// 下書きを全部消す。reason の下書きは公開せず消す。同じトランザクションの中で呼ぶ（決まり5）。
func (s *Service) closeStageDrafts(ctx context.Context, revisionID uuid.UUID, stageOrd int, now time.Time) error {
	return tx.Bypass(ctx, func(ctx context.Context) error {
		drafts, err := s.ReviewDrafts.Drafts(ctx, revisionID, stageOrd)
		if err != nil {
			return err
		}
		n := 0
		for _, d := range drafts {
			if d.Kind != DraftComment {
				continue
			}
			// 1 マイクロ秒ずつずらして、作った順を保つ
			if err := s.Comments.AddComment(ctx, draftComment(d, now, n)); err != nil {
				return err
			}
			n++
		}
		return s.ReviewDrafts.DeleteDrafts(ctx, revisionID, stageOrd)
	})
}

// draftComment は下書きから公開するコメントを作る（作った人・段・部分ごとの書いた人を残す）。
func draftComment(d ReviewDraft, now time.Time, order int) Comment {
	stageOrd := d.StageOrd
	return Comment{ID: uuid.New(), RevisionID: d.RevisionID, Pointer: d.Pointer, ParentID: d.ParentID,
		AuthorID: d.CreatedBy, Body: d.Body, CreatedAt: now.Add(time.Duration(order) * time.Microsecond),
		StageOrd: &stageOrd, Segments: d.Segments}
}

// touchEditor は編集した人を新しい順の先頭に置く（同じ人は一つにし、時刻を更新する）。
func touchEditor(editors []DraftEditor, person uuid.UUID, at time.Time) []DraftEditor {
	out := []DraftEditor{{PersonID: person, At: at}}
	for _, e := range editors {
		if e.PersonID != person {
			out = append(out, e)
		}
	}
	return out
}

// draftViews は下書きを見る人から見た形にする（名前は、つないだ部分と編集した人の分だけ読む）。
func (s *Service) draftViews(ctx context.Context, viewer uuid.UUID, drafts []ReviewDraft) ([]ReviewDraftView, error) {
	var ids []uuid.UUID
	for _, d := range drafts {
		ids = append(ids, d.CreatedBy)
		for _, seg := range d.Segments {
			ids = append(ids, seg.PersonID)
		}
		for _, e := range d.Editors {
			ids = append(ids, e.PersonID)
		}
	}
	seen := map[uuid.UUID]bool{}
	uniq := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			uniq = append(uniq, id)
		}
	}
	names, err := s.Store.PersonNames(ctx, uniq)
	if err != nil {
		return nil, err
	}
	out := make([]ReviewDraftView, 0, len(drafts))
	for _, d := range drafts {
		v := ReviewDraftView{ID: d.ID, Kind: d.Kind, Pointer: d.Pointer, ParentID: d.ParentID, Body: d.Body,
			Version: d.Version, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt,
			Segments: []SegmentView{}, Editors: []EditorView{}}
		for _, seg := range d.Segments {
			v.Segments = append(v.Segments, SegmentView{PersonID: seg.PersonID, Name: names[seg.PersonID],
				Mine: seg.PersonID == viewer, Text: seg.Text})
		}
		for _, e := range d.Editors {
			v.Editors = append(v.Editors, EditorView{PersonID: e.PersonID, Name: names[e.PersonID],
				Mine: e.PersonID == viewer, At: e.At})
		}
		out = append(out, v)
	}
	return out, nil
}

// oneDraftView は一件の下書きを、見る人から見た形にする。
func (s *Service) oneDraftView(ctx context.Context, viewer uuid.UUID, d ReviewDraft) (ReviewDraftView, error) {
	var out []ReviewDraftView
	err := tx.Bypass(ctx, func(ctx context.Context) (err error) {
		out, err = s.draftViews(ctx, viewer, []ReviewDraft{d})
		return err
	})
	if err != nil {
		return ReviewDraftView{}, err
	}
	return out[0], nil
}
