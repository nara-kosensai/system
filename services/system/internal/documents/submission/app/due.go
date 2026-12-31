package app

import (
	"context"
	"errors"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// 団体ごとの締切の延長（11-FR-87）。

// TopicDueChanged は、一つの参加の締切を延ばした・取り消したとき（11-FR-87。通知と督促の作り直しの元）
const TopicDueChanged = "submission.due_changed"

// DueChanged はその参加の新しい締切。
type DueChanged struct {
	RequirementID   uuid.UUID `json:"requirementId"`
	ParticipationID uuid.UUID `json:"participationId"`
	DueAt           time.Time `json:"dueAt"`
}

// ErrDueExtension は、延長の内容が決まりに合わないとき（締切のないフォーム・元の締切か今より前・対象でない団体）。
var ErrDueExtension = errors.New("submission: the extended due date is invalid")

// MaxDueReason は延長の理由の長さの上限（字）。
const MaxDueReason = 200

// DueExtension は参加の締切の延長の一件。
type DueExtension struct {
	RequirementID     uuid.UUID
	ParticipationID   uuid.UUID
	OrganizationName  string
	ParticipationName string
	DueAt             time.Time
	Reason            string
	GrantedBy         uuid.UUID
	GrantedByName     string
	UpdatedAt         time.Time
}

// rulesFor は提出に効く設定を、その参加の締切で返す。
func (s *Service) rulesFor(ctx context.Context, sub Submission) (Rules, error) {
	r, err := s.Store.Rules(ctx, sub.RequirementID)
	if err != nil || r.DueAt == nil {
		return r, err
	}
	ext, err := s.Store.ExtendedDue(ctx, sub.RequirementID, sub.ParticipationID)
	if err != nil {
		return Rules{}, err
	}
	if ext != nil {
		r.DueAt = ext
	}
	return r, nil
}

// DueExtensions は要件の締切と、延長した参加を返す。
func (s *Service) DueExtensions(ctx context.Context, requirementID uuid.UUID) (*time.Time, []DueExtension, error) {
	r, err := s.Store.Rules(ctx, requirementID)
	if err != nil {
		return nil, nil, err
	}
	list, err := s.Store.DueExtensions(ctx, requirementID)
	return r.DueAt, list, err
}

// ExtendDue は参加の締切を延ばす。延ばしてある参加は、新しい締切に置き換える。締切が変わった参加だけに知らせる。
func (s *Service) ExtendDue(ctx context.Context, by, requirementID uuid.UUID, participationIDs []uuid.UUID, dueAt time.Time, reason string) error {
	now := s.Now()
	if len(participationIDs) == 0 || utf8.RuneCountInString(reason) > MaxDueReason || !dueAt.After(now) {
		return ErrDueExtension
	}
	return s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.ShareRequirement(ctx, requirementID); err != nil {
			return err
		}
		r, err := s.Store.Rules(ctx, requirementID)
		if err != nil {
			return err
		}
		if !r.Published || r.DueAt == nil || !dueAt.After(*r.DueAt) {
			return ErrDueExtension
		}
		targets, err := s.Store.RequirementParticipations(ctx, requirementID)
		if err != nil {
			return err
		}
		done := map[uuid.UUID]bool{}
		for _, pid := range participationIDs {
			if done[pid] {
				continue
			}
			done[pid] = true
			if !slices.Contains(targets, pid) {
				return ErrDueExtension
			}
			before, err := s.Store.ExtendedDue(ctx, requirementID, pid)
			if err != nil {
				return err
			}
			if err := s.Store.PutDueExtension(ctx, DueExtension{RequirementID: requirementID, ParticipationID: pid,
				DueAt: dueAt, Reason: reason, GrantedBy: by, UpdatedAt: now}); err != nil {
				return err
			}
			if before != nil && before.Equal(dueAt) {
				continue // 理由だけを直した
			}
			if err := s.publishDue(ctx, requirementID, pid, dueAt); err != nil {
				return err
			}
		}
		return nil
	})
}

// CancelDueExtension は延長を取り消して、元の締切に戻す。
func (s *Service) CancelDueExtension(ctx context.Context, requirementID, participationID uuid.UUID) error {
	return s.Store.InTx(ctx, func(ctx context.Context) error {
		if err := s.Store.ShareRequirement(ctx, requirementID); err != nil {
			return err
		}
		r, err := s.Store.Rules(ctx, requirementID)
		if err != nil {
			return err
		}
		before, err := s.Store.ExtendedDue(ctx, requirementID, participationID)
		if err != nil {
			return err
		}
		ok, err := s.Store.DeleteDueExtension(ctx, requirementID, participationID)
		if err != nil {
			return err
		}
		if !ok {
			return domain.ErrNotFound
		}
		if before == nil || r.DueAt == nil || !r.Published {
			return nil // 効いていなかった延長
		}
		return s.publishDue(ctx, requirementID, participationID, *r.DueAt)
	})
}

func (s *Service) publishDue(ctx context.Context, requirementID, participationID uuid.UUID, dueAt time.Time) error {
	if s.Events == nil {
		return nil
	}
	return s.Events.Publish(ctx, TopicDueChanged, requirementID,
		DueChanged{RequirementID: requirementID, ParticipationID: participationID, DueAt: dueAt})
}
