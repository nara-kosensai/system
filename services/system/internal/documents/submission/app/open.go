package app

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	docdomain "github.com/fumikun/hr/services/system/internal/documents/domain"
	"github.com/fumikun/hr/services/system/internal/documents/submission/domain"
)

// Participations は年度の参加（対象の種類で絞る）と、その構成員を返す（directory の port）。
type Participations interface {
	// ParticipationsFor は年度の参加の ID を返す。kinds が空なら全部（11-FR-13）。conds があれば、その答えに合う参加だけ（11-FR-10）
	ParticipationsFor(ctx context.Context, fiscalYearID uuid.UUID, kinds []string, conds []docdomain.TargetCondition) ([]uuid.UUID, error)
	// MemberPersons は参加の構成員（所属の人）を返す（11-FR-72 の member）。roles が空なら全員、あれば所属の役割がそのどれかの人
	MemberPersons(ctx context.Context, participationID uuid.UUID, roles []string) ([]uuid.UUID, error)
}

// OpenRequirement は要件を公開したとき、対象の参加ごとに未着手の提出を作る（11-FR-13）。
// 返すのは作った件数。公開の状態そのものは書類の側で変える。
func (s *Service) OpenRequirement(ctx context.Context, requirementID uuid.UUID) (int, error) {
	rules, err := s.Store.Rules(ctx, requirementID)
	if err != nil {
		return 0, err
	}
	ids, err := s.Participations.ParticipationsFor(ctx, rules.FiscalYearID, rules.TargetKinds, rules.TargetConditions)
	if err != nil {
		return 0, err
	}
	n := 0
	err = s.Store.InTx(ctx, func(ctx context.Context) error {
		for _, pid := range ids {
			if rules.RespondentScope == "member" {
				people, err := s.Participations.MemberPersons(ctx, pid, rules.RespondentRoles)
				if err != nil {
					return err
				}
				for i := range people {
					person := people[i]
					if _, err := s.Create(ctx, pid, requirementID, &person); err != nil {
						return err
					}
					n++
				}
				continue
			}
			if _, err := s.Create(ctx, pid, requirementID, nil); err != nil {
				return err
			}
			n++
		}
		if s.Events == nil {
			return nil
		}
		// 対象者への通知の元（11-FR-86）。対象の参加がなければ、受け取る人もいない
		return s.Events.Publish(ctx, TopicRequirementOpened, requirementID, RequirementOpened{RequirementID: requirementID, Name: rules.Name, DueAt: rules.DueAt})
	})
	return n, err
}

// Target は参加に効く公開済みの要件（SyncParticipation が見る）。
type Target struct {
	RequirementID   uuid.UUID
	RespondentScope string // participation か member
	RespondentRoles []string
}

// SyncParticipation は参加の提出を、いま公開されている要件と構成員に合わせて作り足す（11-FR-13・72）。
// 公開のあとにできた参加や、あとから加わった構成員にも提出を作る。作ってあるものは作らない（何度呼んでもよい）。
// 作った件数を返す。却下された参加は対象外（Store が除く）。
func (s *Service) SyncParticipation(ctx context.Context, participationID uuid.UUID) (int, error) {
	targets, err := s.Store.PublishedTargets(ctx, participationID)
	if err != nil {
		return 0, err
	}
	n := 0
	err = s.Store.InTx(ctx, func(ctx context.Context) error {
		for _, t := range targets {
			if t.RespondentScope == "member" {
				people, err := s.Participations.MemberPersons(ctx, participationID, t.RespondentRoles)
				if err != nil {
					return err
				}
				for i := range people {
					person := people[i]
					ok, err := s.insertIfAbsent(ctx, participationID, t.RequirementID, &person)
					if err != nil {
						return err
					}
					if ok {
						n++
					}
				}
				continue
			}
			ok, err := s.insertIfAbsent(ctx, participationID, t.RequirementID, nil)
			if err != nil {
				return err
			}
			if ok {
				n++
			}
		}
		return nil
	})
	return n, err
}

// insertIfAbsent は未着手の提出を作る。同じ参加・要件・回答者のものがあれば作らず false を返す。
func (s *Service) insertIfAbsent(ctx context.Context, participationID, requirementID uuid.UUID, respondentID *uuid.UUID) (bool, error) {
	sub := Submission{ID: uuid.New(), ParticipationID: participationID, RequirementID: requirementID, RespondentID: respondentID,
		Status: domain.StatusNotStarted, Draft: json.RawMessage(`{}`), Version: 1, UpdatedAt: s.Now()}
	// 公開後の編集と同時に作っても、古い様式の版を指さないようにする
	if err := s.Store.ShareRequirement(ctx, requirementID); err != nil {
		return false, err
	}
	ok, err := s.Store.InsertIfAbsent(ctx, sub)
	if err != nil || !ok || s.Events == nil {
		return ok, err
	}
	// 新しい未着手の提出で出展可の判定が変わりうるので、状態の変化として知らせる（10-FR-31・11-FR-26）
	return true, s.Events.Publish(ctx, TopicStatusChanged, sub.ID, StatusChanged{
		SubmissionID: sub.ID, ParticipationID: participationID, RequirementID: requirementID,
		From: "", To: sub.Status, At: sub.UpdatedAt,
	})
}
