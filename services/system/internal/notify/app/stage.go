package app

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/notify/domain"
)

// PendingStage は審査の中の段（審査待ち）。Recipients は審査者と段の責任者（12-FR-21）。
type PendingStage struct {
	SubmissionID    uuid.UUID
	Position        int
	RequirementName string
	StartedAt       time.Time
	BusinessDays    int
	Recipients      []uuid.UUID
}

// StageStore は審査プロセスの期限の保存先。
type StageStore interface {
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
	// PendingStages は、今、審査中の段（審査者と責任者を含む）を返す
	PendingStages(ctx context.Context) ([]PendingStage, error)
	// ClaimStageAlert は、この段の超過の通知を一人に一度だけ書く。すでにあれば false
	ClaimStageAlert(ctx context.Context, submissionID uuid.UUID, position int, personID uuid.UUID, at time.Time) (bool, error)
}

// ClosedSource は休業日を読む口（12-FR-22）。
type ClosedSource interface {
	ClosedDays(ctx context.Context, from, to time.Time) ([]time.Time, error)
}

// StageAlerts は、段の期限を過ぎた審査を、審査者と責任者の受信箱に知らせる（12-FR-21）。
type StageAlerts struct {
	Store    StageStore
	Inbox    *Service
	Calendar ClosedSource
	Now      func() time.Time
}

// RunDaily は期限を過ぎた段を知らせる。知らせた件数を返す。
func (a *StageAlerts) RunDaily(ctx context.Context) (int, error) {
	now := a.Now()
	stages, err := a.Store.PendingStages(ctx)
	if err != nil {
		return 0, err
	}
	// 休業日は、期限を数えるのに足りる範囲（前後1年）を読む
	closed, err := a.Calendar.ClosedDays(ctx, now.AddDate(-1, 0, 0), now.AddDate(1, 0, 0))
	if err != nil {
		return 0, err
	}
	cal := domain.NewCalendar(closed)
	sent := 0
	for _, st := range stages {
		due := domain.StageDueAt(st.StartedAt, st.BusinessDays, cal)
		if !domain.StageOverdue(due, now) {
			continue
		}
		for _, person := range st.Recipients {
			var claimed bool
			err := a.Store.InTx(ctx, func(ctx context.Context) error {
				ok, err := a.Store.ClaimStageAlert(ctx, st.SubmissionID, st.Position, person, now)
				if err != nil || !ok {
					return err
				}
				claimed = true
				_, err = a.Inbox.Add(ctx, NewItem{
					PersonID: person,
					Kind:     domain.KindNotice,
					Title:    "審査の期限を過ぎています：" + st.RequirementName,
					Body:     fmt.Sprintf("審査の期限: %s", due.In(domain.JST).Format("2006年1月2日")),
					Link:     fmt.Sprintf("/submissions/%s", st.SubmissionID),
					DueAt:    &due,
					Source:   "documents",
				})
				return err
			})
			if err != nil {
				return sent, err
			}
			if claimed {
				sent++
			}
		}
	}
	return sent, nil
}
