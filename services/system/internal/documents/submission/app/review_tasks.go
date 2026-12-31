package app

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// 審査プロセスのイベント（11-FR-30）。段の進みは状態が変わらないので、別のトピックで出す。
const (
	// TopicStageStarted は審査プロセスが始まったとき（提出・再提出で submitted になったとき、承認で次の段に進んだとき）
	TopicStageStarted = "submission.stage_started"
	// TopicStageEnded は審査者が承認したとき（段が通ったか、まだか）
	TopicStageEnded = "submission.stage_ended"
)

// StageStarted は段が始まったイベントの中身。
type StageStarted struct {
	SubmissionID      uuid.UUID `json:"submissionId"`
	RevisionID        uuid.UUID `json:"revisionId"`
	ParticipationID   uuid.UUID `json:"participationId"`
	RequirementName   string    `json:"requirementName"`
	OrganizationName  string    `json:"organizationName"`
	ParticipationName string    `json:"participationName"`
	Position          int       `json:"position"`
	Role              string    `json:"role"`
	StartedAt         time.Time `json:"startedAt"`
	DeadlineDays      int       `json:"deadlineBusinessDays"`
}

// StageEnded は審査者の承認のイベントの中身。Passed は段の通過条件を満たしたか。
type StageEnded struct {
	SubmissionID uuid.UUID `json:"submissionId"`
	RevisionID   uuid.UUID `json:"revisionId"`
	Position     int       `json:"position"`
	ReviewerID   uuid.UUID `json:"reviewerId"`
	Passed       bool      `json:"passed"`
}

// ReviewTask は審査の「やること」の対応表の一行（改訂・段・人で一つ）。
type ReviewTask struct {
	SubmissionID uuid.UUID
	RevisionID   uuid.UUID
	Position     int
	PersonID     uuid.UUID
	ItemID       uuid.UUID
	At           time.Time
}

// TaskFilter は未完了の「やること」の絞り込み。nil の項目は絞らない。
type TaskFilter struct {
	SubmissionID *uuid.UUID
	RevisionID   *uuid.UUID
	Position     *int
	PersonID     *uuid.UUID
}

// ReviewTasks は審査の「やること」を、段の始まりと終わりに合わせて作り、完了にする（11-FR-30）。
// 同じ改訂・段・人では一件だけ作る。判断した人の分は、その人の判断で完了にする。段が通ったら段の全員分を完了にする。
// 差し戻し・却下・取り下げ・承認は、提出の状態が変わったときに、その提出の残りを完了にする。
type ReviewTasks struct {
	Store     Store
	Reviewers Reviewers
	Inbox     Inbox
	Due       DueCalc
}

// StageStarted は段の担当の受信箱に、やることを一件ずつ作る（まだなければ）。
// イベントは遅れて・再送で届くので、届いた時点で提出がまだその改訂・その段の審査待ちのときだけ作る（取り下げや承認のあとに残さない）。
// その段をもう承認した人の分は作らない。期限は、計算の材料がなければ付けない（s.Due と同じ扱い）。
func (t *ReviewTasks) StageStarted(ctx context.Context, ev StageStarted) error {
	return tx.Bypass(ctx, func(ctx context.Context) error { return t.stageStarted(ctx, ev) })
}

func (t *ReviewTasks) stageStarted(ctx context.Context, ev StageStarted) error {
	cur, err := t.Store.Get(ctx, ev.SubmissionID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if cur.Status != domain.StatusSubmitted && cur.Status != domain.StatusReviewing {
		return nil
	}
	stage := cur.CurrentStage
	if stage < 1 {
		stage = 1
	}
	if stage != ev.Position {
		return nil
	}
	revs, err := t.Store.Revisions(ctx, ev.SubmissionID)
	if err != nil {
		return err
	}
	if len(revs) == 0 || revs[len(revs)-1].ID != ev.RevisionID {
		return nil
	}
	assignees, err := t.Reviewers.Assignees(ctx, ev.ParticipationID, ev.Role)
	if err != nil {
		return err
	}
	approvers, err := t.Store.Approvers(ctx, ev.RevisionID, ev.Position)
	if err != nil {
		return err
	}
	var due *time.Time
	if t.Due != nil {
		d, err := t.Due.StageDue(ctx, ev.StartedAt, ev.DeadlineDays)
		if err != nil {
			return err
		}
		due = &d
	}
	seen := map[uuid.UUID]bool{}
	for _, person := range assignees {
		if seen[person] || slices.Contains(approvers, person) {
			continue
		}
		seen[person] = true
		err := t.Store.InTx(ctx, func(ctx context.Context) error {
			ok, err := t.Store.TaskExists(ctx, ev.RevisionID, ev.Position, person)
			if err != nil || ok {
				return err
			}
			id := uuid.New()
			if err := t.Inbox.AddTodo(ctx, TodoItem{ID: id, PersonID: person,
				Title:  "審査待ち: " + ev.RequirementName,
				Body:   ev.OrganizationName + "・" + ev.ParticipationName,
				Link:   "/submissions/" + ev.SubmissionID.String(),
				DueAt:  due,
				Source: "documents",
			}); err != nil {
				return err
			}
			return t.Store.AddTask(ctx, ReviewTask{SubmissionID: ev.SubmissionID, RevisionID: ev.RevisionID,
				Position: ev.Position, PersonID: person, ItemID: id, At: ev.StartedAt})
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// StageEnded は承認した人の「やること」を完了にする。段が通ったら、その段の全員分を完了にする。
func (t *ReviewTasks) StageEnded(ctx context.Context, ev StageEnded) error {
	f := TaskFilter{RevisionID: &ev.RevisionID, Position: &ev.Position}
	if !ev.Passed {
		f.PersonID = &ev.ReviewerID
	}
	return t.complete(ctx, f)
}

// StatusChanged は、提出が審査の外に出た（取り下げ・差し戻し・却下・承認）とき、その提出の残りを完了にする。
func (t *ReviewTasks) StatusChanged(ctx context.Context, ev StatusChanged) error {
	switch ev.To {
	case domain.StatusDraft, domain.StatusReturned, domain.StatusRejected, domain.StatusApproved:
	default:
		return nil
	}
	id := ev.SubmissionID
	return t.complete(ctx, TaskFilter{SubmissionID: &id})
}

// complete は絞り込みに合う未完了の「やること」を完了にする。
func (t *ReviewTasks) complete(ctx context.Context, f TaskFilter) error {
	return t.Store.InTx(ctx, func(ctx context.Context) error {
		ids, err := t.Store.OpenTaskItems(ctx, f)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := t.Inbox.CompleteTodo(ctx, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// publishStageStarted は段が始まったことを出す（提出の処理の中で呼ぶ。同じ変更の中で一緒に残す）。
func (s *Service) publishStageStarted(ctx context.Context, sub Submission, revisionID uuid.UUID, stage Stage, at time.Time, requirementName string) error {
	part, err := s.Store.ParticipationInfo(ctx, sub.ParticipationID)
	if err != nil {
		return err
	}
	return s.Events.Publish(ctx, TopicStageStarted, sub.ID, StageStarted{
		SubmissionID: sub.ID, RevisionID: revisionID, ParticipationID: sub.ParticipationID,
		RequirementName: requirementName, OrganizationName: part.OrganizationName, ParticipationName: part.Name,
		Position: stage.Position, Role: stage.Role, StartedAt: at, DeadlineDays: stage.DeadlineBusinessDays,
	})
}
