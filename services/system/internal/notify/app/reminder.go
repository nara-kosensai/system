// Package app の督促（SPEC-12 12-FR-20〜23）。定期ジョブから毎朝呼ばれ、締切の近い未提出の人に受信箱の「やること」を入れる。
package app

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/system/internal/notify/domain"
)

// Deadline は、締切のある要件と、その対象の参加の代表者（12-FR-20）。
type Deadline struct {
	RequirementID    uuid.UUID
	RequirementName  string
	FormName         string
	OrganizationName string
	ParticipationID  uuid.UUID
	PersonID         uuid.UUID
	DueAt            time.Time
	// Respondent は構成員ごとの回答（11-FR-72）の督促か。その回答はまだ未回答の人だけが返る（Submitted を見ない）
	Respondent bool
}

// ReminderStore は督促の保存先。
type ReminderStore interface {
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
	// DeadlinesBetween は、締切が [from, to) にある公開済みの必須の要件と、その対象の参加の代表者を返す（終わった・止まった参加は除く）
	DeadlinesBetween(ctx context.Context, from, to time.Time) ([]Deadline, error)
	// Submitted は、その参加がその要件をもう提出しているか
	Submitted(ctx context.Context, participationID, requirementID uuid.UUID) (bool, error)
	// RespondentDeadlinesBetween は、締切が [from, to) にある構成員ごとのアンケート（respondent_scope = member）のうち、
	// まだ未回答の人（未着手・下書き・差し戻し）を返す（AC §8.7。終わった・止まった参加は除く）
	RespondentDeadlinesBetween(ctx context.Context, from, to time.Time) ([]Deadline, error)
	// ClaimReminder は督促の記録を書く。同じ督促が記録済みなら false（送らない・12-FR-23）
	ClaimReminder(ctx context.Context, requirementID, participationID, personID uuid.UUID, kind string, at time.Time) (bool, error)
	// ResetReminders は参加の督促の記録を消し、前の締切で入れた「やること」を終わらせる（締切が変わったとき。11-FR-87）
	ResetReminders(ctx context.Context, requirementID, participationID uuid.UUID, at time.Time) error
}

// Reminders は締切の督促を作るユースケース（12-FR-20・23）。
type Reminders struct {
	Store ReminderStore
	Inbox *Service
	Now   func() time.Time
}

// RunDaily は今日送るべき督促を、受信箱の「やること」として入れる。送った件数を返す。
// 同じ日に何度呼んでも、督促は一人一件だけ（記録で防ぐ）。
func (r *Reminders) RunDaily(ctx context.Context) (int, error) {
	now := r.Now()
	today := time.Date(now.In(domain.JST).Year(), now.In(domain.JST).Month(), now.In(domain.JST).Day(), 0, 0, 0, 0, domain.JST)
	// 前日から7日後までの締切が対象（前日・超過・7日前を含む）
	list, err := r.Store.DeadlinesBetween(ctx, today.AddDate(0, 0, -1), today.AddDate(0, 0, 8))
	if err != nil {
		return 0, err
	}
	respondents, err := r.Store.RespondentDeadlinesBetween(ctx, today.AddDate(0, 0, -1), today.AddDate(0, 0, 8))
	if err != nil {
		return 0, err
	}
	list = append(list, respondents...)
	sent := 0
	for _, d := range list {
		kinds := domain.ReminderKindsOn(d.DueAt, now)
		if len(kinds) == 0 {
			continue
		}
		if !d.Respondent {
			done, err := r.Store.Submitted(ctx, d.ParticipationID, d.RequirementID)
			if err != nil {
				return sent, err
			}
			if done {
				continue
			}
		}
		for _, kind := range kinds {
			ok, err := r.send(ctx, d, kind, now)
			if err != nil {
				return sent, err
			}
			if ok {
				sent++
			}
		}
	}
	return sent, nil
}

// send は督促を一件、記録と受信箱の項目を一緒に書く（どちらか片方だけにならないよう一つの処理にする）。
func (r *Reminders) send(ctx context.Context, d Deadline, kind string, now time.Time) (bool, error) {
	var claimed bool
	err := r.Store.InTx(ctx, func(ctx context.Context) error {
		ok, err := r.Store.ClaimReminder(ctx, d.RequirementID, d.ParticipationID, d.PersonID, kind, now)
		if err != nil || !ok {
			return err
		}
		claimed = true
		_, err = r.Inbox.Add(ctx, NewItem{
			PersonID: d.PersonID,
			Kind:     domain.KindTodo,
			Title:    reminderTitle(kind, d.RequirementName),
			Body:     reminderBody(d),
			Link:     ReminderLink(d.RequirementID, d.ParticipationID),
			DueAt:    &d.DueAt,
			Source:   "documents",
		})
		return err
	})
	return claimed, err
}

// ReminderLink は督促の「やること」が開く先。締切が変わったとき、前の督促を探すのにも使う。
func ReminderLink(requirementID, participationID uuid.UUID) string {
	return fmt.Sprintf("/requirements/%s?participation=%s", requirementID, participationID)
}

// reminderBody は督促の本文（12-FR-24）: 締切・様式名・団体名。顧客コードは参加の項目が入ってから足す（SPEC-10）。
func reminderBody(d Deadline) string {
	return fmt.Sprintf("締切: %s\n様式: %s\n団体: %s",
		d.DueAt.In(domain.JST).Format("2006年1月2日 15時04分"), d.FormName, d.OrganizationName)
}

// reminderTitle は督促の題名（12-FR-24 の本文の一部）。
func reminderTitle(kind, name string) string {
	switch kind {
	case domain.ReminderWeekBefore:
		return "締切の7日前です：" + name
	case domain.ReminderDayBefore:
		return "明日が締切です：" + name
	default:
		return "締切を過ぎています：" + name
	}
}
