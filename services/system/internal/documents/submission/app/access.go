package app

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// ErrSubmitNotAllowed は、読めるが書けない人が下書きを書く・提出するとき（11-FR-20・72）。
var ErrSubmitNotAllowed = errors.New("submission: you cannot edit this submission")

// Members は人の所属の役割を返す（directory の port。閲覧と提出の許可に使う）。
type Members interface {
	// MemberRoles は人が参加の所属のときの役割を返す。所属でなければ空
	MemberRoles(ctx context.Context, personID, participationID uuid.UUID) ([]string, error)
}

// Viewer は操作する人（認可の判定に使う）。
type Viewer struct {
	PersonID uuid.UUID
	IsAdmin  bool
}

// Access は人が提出を読めるか・書けるかを返す（11-FR-72・33）。
// 管理者は全部。回答者ごとのアンケートは回答者本人が書け、ほかの構成員は読めない。参加の提出は構成員が読め、
// 提出できる役割なら書ける。要件の段の担当は読むだけ。所属の確かめる先がなければ閉じた側に倒す。
func (s *Service) Access(ctx context.Context, v Viewer, sub Submission) (canRead, canEdit bool, err error) {
	if v.IsAdmin {
		return true, true, nil
	}
	if sub.RespondentID != nil && *sub.RespondentID == v.PersonID {
		return true, true, nil
	}
	var roles []string
	if sub.RespondentID == nil && s.Members != nil {
		var err error
		if roles, err = s.Members.MemberRoles(ctx, v.PersonID, sub.ParticipationID); err != nil {
			return false, false, err
		}
	}
	if len(roles) > 0 {
		rules, err := s.Store.Rules(ctx, sub.RequirementID)
		if err != nil {
			return false, false, err
		}
		for _, r := range roles {
			if slices.Contains(rules.SubmitterRoles, r) {
				return true, true, nil
			}
		}
		return true, false, nil
	}
	if sub.RespondentID == nil {
		// 提出前の確認の対象者は読める（書けるようにはならない。11-FR-81）
		ok, err := s.isConfirmerOf(ctx, v.PersonID, sub)
		if err != nil {
			return false, false, err
		}
		if ok {
			return true, false, nil
		}
	}
	ok, err := s.isReviewerOf(ctx, v.PersonID, sub)
	return ok, false, err
}

// isReviewerOf は人が、要件のどれかの段の審査の担当かを返す（11-FR-33）。
func (s *Service) isReviewerOf(ctx context.Context, person uuid.UUID, sub Submission) (bool, error) {
	if s.Reviewers == nil {
		return false, nil
	}
	stages, err := s.Store.Stages(ctx, sub.RequirementID)
	if err != nil {
		return false, err
	}
	for _, st := range stages {
		assignees, err := s.Reviewers.Assignees(ctx, sub.ParticipationID, st.Role)
		if err != nil {
			return false, err
		}
		if slices.Contains(assignees, person) {
			return true, nil
		}
	}
	return false, nil
}

// isConfirmerOf は人が、提出の確認の役割を今の名簿で持つ対象者かを返す（11-FR-81）。
func (s *Service) isConfirmerOf(ctx context.Context, person uuid.UUID, sub Submission) (bool, error) {
	rules, err := s.Store.Rules(ctx, sub.RequirementID)
	if err != nil {
		return false, err
	}
	if len(rules.ConfirmRoles) == 0 {
		return false, nil
	}
	holders, err := s.Store.Holders(ctx, sub.ParticipationID, rules.ConfirmRoles)
	if err != nil {
		return false, err
	}
	for _, role := range rules.ConfirmRoles {
		if slices.Contains(holders[role], person) {
			return true, nil
		}
	}
	return false, nil
}

// ReadableSubmission は読める提出を返す。読めなければ domain.ErrNotFound（存在を隠す）。
func (s *Service) ReadableSubmission(ctx context.Context, v Viewer, id uuid.UUID) (Submission, error) {
	sub, err := s.Store.Get(ctx, id)
	if err != nil {
		return Submission{}, err
	}
	canRead, _, err := s.Access(ctx, v, sub)
	if err != nil {
		return Submission{}, err
	}
	if !canRead {
		return Submission{}, domain.ErrNotFound
	}
	return sub, nil
}

// ComparableSubmission は、版どうしの違いを見られる提出を返す（11-FR-42）。見られるのは審査の担当と管理者だけ。
// 読めなければ domain.ErrNotFound、読めるだけ（団体の構成員など）なら domain.ErrReviewNotAllowed。
func (s *Service) ComparableSubmission(ctx context.Context, v Viewer, id uuid.UUID) (Submission, error) {
	sub, err := s.ReadableSubmission(ctx, v, id)
	if err != nil || v.IsAdmin {
		return sub, err
	}
	ok, err := s.isReviewerOf(ctx, v.PersonID, sub)
	if err != nil {
		return Submission{}, err
	}
	if !ok {
		return Submission{}, domain.ErrReviewNotAllowed
	}
	return sub, nil
}

// ReadableAttachment は、ファイルを添付している提出のどれかを人が読めるかを返す（11-FR-53）。
// 添付先がなければ偽。読めない提出は数えない。
func (s *Service) ReadableAttachment(ctx context.Context, v Viewer, fileID uuid.UUID) (bool, error) {
	ids, err := s.Store.SubmissionsWithFile(ctx, fileID)
	if err != nil {
		return false, err
	}
	for _, id := range ids {
		_, err := s.ReadableSubmission(ctx, v, id)
		if errors.Is(err, domain.ErrNotFound) {
			continue
		}
		if err != nil {
			return false, err
		}
		return true, nil
	}
	return false, nil
}

// ReadableFormVersion は、人がその様式の版を使う要件の提出を一つでも読めるかを返す（11-FR-06）。
// 雛形のファイルを配る前の確かめに使う。管理者は真。読めない提出は数えない。
func (s *Service) ReadableFormVersion(ctx context.Context, v Viewer, formVersionID uuid.UUID) (bool, error) {
	if v.IsAdmin {
		return true, nil
	}
	ids, err := s.Store.SubmissionsOfFormVersion(ctx, formVersionID)
	if err != nil {
		return false, err
	}
	for _, id := range ids {
		_, err := s.ReadableSubmission(ctx, v, id)
		if errors.Is(err, domain.ErrNotFound) {
			continue
		}
		if err != nil {
			return false, err
		}
		return true, nil
	}
	return false, nil
}

// EditableSubmission は書ける提出を返す。読めなければ domain.ErrNotFound、読めるだけなら ErrSubmitNotAllowed。
func (s *Service) EditableSubmission(ctx context.Context, v Viewer, id uuid.UUID) (Submission, error) {
	sub, err := s.Store.Get(ctx, id)
	if err != nil {
		return Submission{}, err
	}
	canRead, canEdit, err := s.Access(ctx, v, sub)
	if err != nil {
		return Submission{}, err
	}
	if !canRead {
		return Submission{}, domain.ErrNotFound
	}
	if !canEdit {
		return Submission{}, ErrSubmitNotAllowed
	}
	return sub, nil
}

// SubmissionOfComment はコメントが属する提出の ID を返す（コメント → 改訂 → 提出）。
func (s *Service) SubmissionOfComment(ctx context.Context, commentID uuid.UUID) (uuid.UUID, error) {
	c, err := s.Comments.Comment(ctx, commentID)
	if err != nil {
		return uuid.Nil, err
	}
	return s.Store.SubmissionOfRevision(ctx, c.RevisionID)
}

// ParticipationSubmissions は参加の提出を返す（11-FR-20・72）。
// 管理者は全部。構成員は、回答者ごとの提出なら回答者本人のものだけ。所属でない人には domain.ErrNotFound。
func (s *Service) ParticipationSubmissions(ctx context.Context, v Viewer, participationID uuid.UUID) ([]Submission, error) {
	all, err := s.Store.ListByParticipation(ctx, participationID)
	if err != nil {
		return nil, err
	}
	if v.IsAdmin {
		return all, nil
	}
	if s.Members == nil {
		return nil, domain.ErrNotFound
	}
	roles, err := s.Members.MemberRoles(ctx, v.PersonID, participationID)
	if err != nil {
		return nil, err
	}
	if len(roles) == 0 {
		return nil, domain.ErrNotFound
	}
	out := []Submission{}
	for _, sub := range all {
		if sub.RespondentID == nil || *sub.RespondentID == v.PersonID {
			out = append(out, sub)
		}
	}
	return out, nil
}
