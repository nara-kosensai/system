package app

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// ErrReviewersNotConfigured は、担当を確かめる先がまだ繋がれていないとき。閉じた側に倒す。
var ErrReviewersNotConfigured = errors.New("submission: reviewer checks are not configured")

// Stage は要件の審査プロセス（11-FR-11）。
type Stage struct {
	Position             int
	Role                 string
	RoleName             string // 担当の名前（reviewer_role の名前）
	PassRule             string
	DeadlineBusinessDays int // 段の期限（営業日）
}

// Review は改訂に対する段ごとの判断（11-FR-31）。書いたあとは変えない。
type Review struct {
	ID           uuid.UUID
	RevisionID   uuid.UUID
	StageOrd     int
	ReviewerID   uuid.UUID
	Decision     string
	Reason       string
	ReviewerData json.RawMessage // 判断とともに残す、審査者だけが書いた項目（11-FR-34）
	// ReasonSegments は理由の部分ごとの書いた人（理由がないときは nil）
	ReasonSegments []domain.Segment
	At             time.Time
}

// Assignments は担当の書き込み（管理者の操作）。全部置き換える。
type Assignments interface {
	// ReplaceRoleAssignments は年度の役割表の担当を置き換える（11-FR-11・33）
	ReplaceRoleAssignments(ctx context.Context, fiscalYearID uuid.UUID, role string, personIDs []uuid.UUID) error
	// ListRoleAssignments は年度の役割表の担当を、人の名前つきで返す
	ListRoleAssignments(ctx context.Context, fiscalYearID uuid.UUID, role string) ([]Assignee, error)
}

// Assignee は役割表の担当の人（名前つき。管理者の画面で名前を出す）。
type Assignee struct {
	ID          uuid.UUID
	DisplayName string
	Email       string
	Affiliation string
}

// RoleAssignments は年度の役割表の担当を返す（役割表に載せる役割だけ）。
func (s *Service) RoleAssignments(ctx context.Context, fiscalYearID uuid.UUID, role string) ([]Assignee, error) {
	if !domain.IsRoleTableRole(role) {
		return nil, domain.ErrRoleInvalid
	}
	return s.Assignments.ListRoleAssignments(ctx, fiscalYearID, role)
}

// SetRoleAssignments は年度の役割表の担当を決める。担当教員の役割は役割表に載せない。
func (s *Service) SetRoleAssignments(ctx context.Context, fiscalYearID uuid.UUID, role string, personIDs []uuid.UUID) error {
	if !domain.IsRoleTableRole(role) {
		return domain.ErrRoleInvalid
	}
	return s.Assignments.ReplaceRoleAssignments(ctx, fiscalYearID, role, personIDs)
}

// Reviewers は担当を返す（directory など他のモジュールの port）。
type Reviewers interface {
	// Assignees は参加の、その役割の担当の人を返す（11-FR-33: 担当教員は参加の担当だけ）
	Assignees(ctx context.Context, participationID uuid.UUID, role string) ([]uuid.UUID, error)
}

// denyReviewers は、担当を確かめる先がないときの既定。全部拒む（閉じた側に倒す）。
type denyReviewers struct{}

func (denyReviewers) Assignees(context.Context, uuid.UUID, string) ([]uuid.UUID, error) {
	return nil, ErrReviewersNotConfigured
}

// DenyReviewers は既定の Reviewers（全部拒む）。
var DenyReviewers Reviewers = denyReviewers{}

// StageOf は提出の今の段を、要件の段から返す。
func StageOf(stages []Stage, cur int) (Stage, bool) {
	for _, st := range stages {
		if st.Position == cur {
			return st, true
		}
	}
	return Stage{}, false
}

// checkReviewer は審査者が今の段を審査できるかを確かめる（11-FR-33）。
// 今の段の役割の担当に含まれること。参加の所属は見ない（11-FR-32 は廃止）。
func (s *Service) checkReviewer(ctx context.Context, reviewer uuid.UUID, participationID uuid.UUID, stage Stage) error {
	assignees, err := s.Reviewers.Assignees(ctx, participationID, stage.Role)
	if err != nil {
		return err
	}
	for _, a := range assignees {
		if a == reviewer {
			return nil
		}
	}
	return domain.ErrReviewNotAllowed
}

// StartReview は審査者が審査を開く。提出は「審査中」になる（11-FR-30）。
func (s *Service) StartReview(ctx context.Context, reviewer, id uuid.UUID, expectedVersion int) (Submission, error) {
	cur, err := s.Store.Get(ctx, id)
	if err != nil {
		return Submission{}, err
	}
	if err := domain.CheckStartReview(cur.Status); err != nil {
		return cur, err
	}
	if cur.Version != expectedVersion {
		return cur, domain.ErrConflict
	}
	stages, err := s.Store.Stages(ctx, cur.RequirementID)
	if err != nil {
		return cur, err
	}
	stage, ok := StageOf(stages, s.firstStage(cur, stages))
	if !ok {
		return cur, domain.ErrNotFound
	}
	if err := s.checkReviewer(ctx, reviewer, cur.ParticipationID, stage); err != nil {
		return cur, err
	}
	next := cur
	now := s.Now()
	next.Status, next.CurrentStage, next.UpdatedAt, next.StageStartedAt = domain.StatusReviewing, stage.Position, now, &now
	if err := s.commit(ctx, &next, cur.Status, expectedVersion, ""); err != nil {
		return cur, err
	}
	return next, nil
}

// firstStage は審査を始める段の順番（提出のとき決めた段）。段がなければ 1。
func (s *Service) firstStage(cur Submission, stages []Stage) int {
	if cur.CurrentStage >= 1 {
		return cur.CurrentStage
	}
	return 1
}

// Decide は審査者が今の段に判断する（承認・差し戻し・却下。11-FR-31）。
// 承認で段の通過条件を満たせば次の段へ。最後の段なら承認済み。判断は改訂に記録する。
func (s *Service) Decide(ctx context.Context, reviewer, id uuid.UUID, expectedVersion int, decision, reason string) (Submission, error) {
	cur, err := s.Store.Get(ctx, id)
	if err != nil {
		return Submission{}, err
	}
	if cur.Status != domain.StatusReviewing {
		return cur, domain.ErrNotReviewing
	}
	if cur.Version != expectedVersion {
		return cur, domain.ErrConflict
	}
	if err := domain.CheckDecision(decision, reason); err != nil {
		return cur, err
	}
	stages, err := s.Store.Stages(ctx, cur.RequirementID)
	if err != nil {
		return cur, err
	}
	stage, ok := StageOf(stages, cur.CurrentStage)
	if !ok {
		return cur, domain.ErrNotFound
	}
	if err := s.checkReviewer(ctx, reviewer, cur.ParticipationID, stage); err != nil {
		return cur, err
	}
	rules, err := s.Store.Rules(ctx, cur.RequirementID)
	if err != nil {
		return cur, err
	}
	revs, err := s.Store.Revisions(ctx, id)
	if err != nil || len(revs) == 0 {
		return cur, errors.Join(domain.ErrNotFound, err)
	}
	rev := revs[len(revs)-1]
	now := s.Now()
	review := Review{ID: uuid.New(), RevisionID: rev.ID, StageOrd: stage.Position, ReviewerID: reviewer,
		Decision: decision, Reason: reason, ReviewerData: cur.ReviewerDraft, At: now}

	next := cur
	next.Version = expectedVersion + 1
	next.UpdatedAt = now
	switch decision {
	case domain.DecisionApprove:
		approvers, err := s.Store.Approvers(ctx, rev.ID, stage.Position)
		if err != nil {
			return cur, err
		}
		approvers = append(approvers, reviewer)
		assignees, err := s.Reviewers.Assignees(ctx, cur.ParticipationID, stage.Role)
		if err != nil {
			return cur, err
		}
		if domain.StagePassed(stage.PassRule, len(assignees), distinctCount(approvers)) {
			next.Status, next.CurrentStage = domain.NextStatusAfterApproval(stage.Position, len(stages))
			if next.Status == domain.StatusApproved {
				next.DecidedAt = &now
				next.StageStartedAt = nil
			} else {
				next.StageStartedAt = &now
			}
		}
	case domain.DecisionReturn:
		next.Status, next.Reason = domain.StatusReturned, reason
	case domain.DecisionReject:
		next.Status, next.Reason, next.DecidedAt = domain.StatusRejected, reason, &now
	}
	from := cur.Status
	// 段が終わったとき（承認で通った・差し戻し・却下）だけ、審査者の項目の下書きを空にする。
	// 通らない承認（通過条件 all）では、書きかけを残す（決まり5）
	stageEnded := decision != domain.DecisionApprove || next.CurrentStage != cur.CurrentStage || next.Status != from
	if stageEnded {
		next.ReviewerDraft = json.RawMessage(`{}`) // 判断に残したので、次の段は空から始める
	}
	err = s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.conformReopened(ctx, from, &next); err != nil {
			return err
		}
		if err := s.Store.Update(ctx, next, expectedVersion); err != nil {
			return err
		}
		// 理由は、段の理由の下書きを引き継いで残す（決まり4）。段が終わる前に読む
		reasonSegs, err := s.reasonOf(ctx, rev.ID, stage.Position, reviewer, reason)
		if err != nil {
			return err
		}
		review.ReasonSegments = reasonSegs
		if err := s.Store.AddReview(ctx, review); err != nil {
			return err
		}
		if stageEnded && s.ReviewDrafts != nil {
			if err := s.closeStageDrafts(ctx, rev.ID, stage.Position, now); err != nil {
				return err
			}
		}
		if decision == domain.DecisionApprove {
			passed := next.CurrentStage != cur.CurrentStage || next.Status != from
			if err := s.Events.Publish(ctx, TopicStageEnded, next.ID, StageEnded{
				SubmissionID: next.ID, RevisionID: rev.ID, Position: stage.Position, ReviewerID: reviewer, Passed: passed,
			}); err != nil {
				return err
			}
			if passed && next.Status == domain.StatusReviewing {
				nextStage, ok := StageOf(stages, next.CurrentStage)
				if ok {
					if err := s.publishStageStarted(ctx, next, rev.ID, nextStage, now, rules.Name); err != nil {
						return err
					}
				}
			}
		}
		if next.Status == from {
			return nil
		}
		if err := domain.CheckTransit(from, next.Status); err != nil {
			return err
		}
		return s.Events.Publish(ctx, TopicStatusChanged, next.ID, StatusChanged{
			SubmissionID: next.ID, ParticipationID: next.ParticipationID, RequirementID: next.RequirementID,
			From: from, To: next.Status, Late: next.Late, Reason: reason, At: now,
		})
	})
	if err != nil {
		return cur, err
	}
	return next, nil
}

// reasonOf は判断の理由の部分ごとの書いた人を作る。理由が空なら nil（承認の理由なし）。
// 段の理由の下書きがあれば、その部分の書いた人を引き継ぐ。なければ判断した人だけ。
func (s *Service) reasonOf(ctx context.Context, revisionID uuid.UUID, stageOrd int, reviewer uuid.UUID, reason string) ([]domain.Segment, error) {
	if reason == "" {
		return nil, nil
	}
	var prev []domain.Segment
	if s.ReviewDrafts != nil {
		// 下書きは RLS で段の担当の人に絞られるので、判断の人の認可のあとで迂回して読む
		err := tx.Bypass(ctx, func(ctx context.Context) error {
			drafts, err := s.ReviewDrafts.Drafts(ctx, revisionID, stageOrd)
			for _, d := range drafts {
				if d.Kind == DraftReason {
					prev = d.Segments
				}
			}
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return domain.Attribute(prev, reason, reviewer), nil
}

func distinctCount(ids []uuid.UUID) int {
	seen := map[uuid.UUID]bool{}
	for _, id := range ids {
		seen[id] = true
	}
	return len(seen)
}

// SaveReviewerData は審査者が審査中に、審査者だけが書ける項目を保存する（11-FR-34）。
// 団体の提出内容（下書き）は変えない。今の段の審査者だけが、審査中に書ける。
func (s *Service) SaveReviewerData(ctx context.Context, reviewer, id uuid.UUID, expectedVersion int, data json.RawMessage) (Submission, error) {
	cur, err := s.Store.Get(ctx, id)
	if err != nil {
		return Submission{}, err
	}
	if cur.Status != domain.StatusReviewing {
		return cur, domain.ErrNotReviewing
	}
	if cur.Version != expectedVersion {
		return cur, domain.ErrConflict
	}
	if err := checkObject(data); err != nil {
		return cur, err
	}
	stages, err := s.Store.Stages(ctx, cur.RequirementID)
	if err != nil {
		return cur, err
	}
	stage, ok := StageOf(stages, cur.CurrentStage)
	if !ok {
		return cur, domain.ErrNotFound
	}
	if err := s.checkReviewer(ctx, reviewer, cur.ParticipationID, stage); err != nil {
		return cur, err
	}
	next := cur
	next.ReviewerDraft, next.UpdatedAt = data, s.Now()
	if err := s.commit(ctx, &next, cur.Status, expectedVersion, ""); err != nil {
		return cur, err
	}
	return next, nil
}
