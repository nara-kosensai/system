package app

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/outbox"
	"github.com/fumikun/hr/libs/go/platform/tx"
	subpg "github.com/fumikun/hr/services/system/internal/documents/submission/adapter/out/pg"
	subapp "github.com/fumikun/hr/services/system/internal/documents/submission/app"
	notifypg "github.com/fumikun/hr/services/system/internal/notify/adapter/out/pg"
	notifyapp "github.com/fumikun/hr/services/system/internal/notify/app"
	notifydomain "github.com/fumikun/hr/services/system/internal/notify/domain"
)

// stageDue は審査プロセスの期限を、通知と同じ暦（休業日）から求める（12-FR-21）。
type stageDue struct{ cal *notifypg.CalendarStore }

// ProvideStageDue は段の期限の計算を作る。
func ProvideStageDue(r *tx.PgxRunner) subapp.DueCalc {
	return stageDue{cal: notifypg.NewCalendarStore(r)}
}

func (d stageDue) StageDue(ctx context.Context, started time.Time, businessDays int) (time.Time, error) {
	closed, err := d.cal.ClosedDays(ctx, started.AddDate(-1, 0, 0), started.AddDate(1, 0, 0))
	if err != nil {
		return time.Time{}, err
	}
	return notifydomain.StageDueAt(started, businessDays, notifydomain.NewCalendar(closed)), nil
}

// inboxTodos は受信箱（notify）を審査の「やること」の口として使う。
type inboxTodos struct{ svc *notifyapp.Service }

func (i inboxTodos) AddTodo(ctx context.Context, it subapp.TodoItem) error {
	_, err := i.svc.Add(ctx, notifyapp.NewItem{ID: it.ID, PersonID: it.PersonID, Kind: notifydomain.KindTodo,
		Title: it.Title, Body: it.Body, Link: it.Link, DueAt: it.DueAt, Source: it.Source})
	return err
}

// AddNotice は人の受信箱にお知らせを入れる（公開後の編集。11-FR-82）。
func (i inboxTodos) AddNotice(ctx context.Context, it subapp.TodoItem) error {
	_, err := i.svc.Add(ctx, notifyapp.NewItem{ID: it.ID, PersonID: it.PersonID, Kind: notifydomain.KindNotice,
		Title: it.Title, Body: it.Body, Link: it.Link, Source: it.Source})
	return err
}

func (i inboxTodos) CompleteTodo(ctx context.Context, id uuid.UUID) error {
	return i.svc.Complete(ctx, id)
}

// reviewTaskSubscriber は審査の「やること」の購読（トピックごとに処理を一つ持つ）。
type reviewTaskSubscriber struct {
	name, topic string
	run         func(ctx context.Context, payload []byte) error
}

func (r reviewTaskSubscriber) Name() string  { return r.name }
func (r reviewTaskSubscriber) Topic() string { return r.topic }
func (r reviewTaskSubscriber) Handle(ctx context.Context, ev outbox.Event) error {
	return r.run(ctx, ev.Payload)
}

// newReviewTaskSubscribers は、段の始まり・承認・提出の状態の変化に合わせて審査の「やること」を作り、完了にする購読者。
// 壊れたイベントは捨てる（submissionSyncSubscriber と同じ決まり）。
func newReviewTaskSubscribers(r *tx.PgxRunner, notify *notifyapp.Service, due subapp.DueCalc) []outbox.Subscriber {
	st := subpg.NewStore(r)
	tasks := &subapp.ReviewTasks{Store: st, Reviewers: subpg.NewReviewers(r), Inbox: inboxTodos{svc: notify}, Due: due}
	confirms := &subapp.ConfirmTasks{Store: st, Inbox: inboxTodos{svc: notify}}
	notices := &subapp.FormNotices{Store: st, Inbox: inboxTodos{svc: notify}}
	reminders := notifypg.NewReminderStore(r)
	return []outbox.Subscriber{
		reviewTaskSubscriber{name: "documents.form-notices.revised", topic: subapp.TopicFormRevised,
			run: func(ctx context.Context, payload []byte) error {
				var ev subapp.FormRevised
				if err := json.Unmarshal(payload, &ev); err != nil {
					return nil
				}
				return notices.Revised(ctx, ev)
			}},
		reviewTaskSubscriber{name: "documents.form-notices.opened", topic: subapp.TopicRequirementOpened,
			run: func(ctx context.Context, payload []byte) error {
				var ev subapp.RequirementOpened
				if err := json.Unmarshal(payload, &ev); err != nil {
					return nil
				}
				return notices.Opened(ctx, ev)
			}},
		reviewTaskSubscriber{name: "documents.form-notices.status-changed", topic: subapp.TopicStatusChanged,
			run: func(ctx context.Context, payload []byte) error {
				var ev subapp.StatusChanged
				if err := json.Unmarshal(payload, &ev); err != nil {
					return nil
				}
				return notices.StatusChanged(ctx, ev)
			}},
		reviewTaskSubscriber{name: "documents.form-notices.due-changed", topic: subapp.TopicDueChanged,
			run: func(ctx context.Context, payload []byte) error {
				var ev subapp.DueChanged
				if err := json.Unmarshal(payload, &ev); err != nil {
					return nil
				}
				return notices.DueChanged(ctx, ev)
			}},
		reviewTaskSubscriber{name: "notify.reminders.due-changed", topic: subapp.TopicDueChanged,
			run: func(ctx context.Context, payload []byte) error {
				var ev subapp.DueChanged
				if err := json.Unmarshal(payload, &ev); err != nil {
					return nil
				}
				return tx.Bypass(ctx, func(ctx context.Context) error {
					return reminders.ResetReminders(ctx, ev.RequirementID, ev.ParticipationID, time.Now())
				})
			}},
		reviewTaskSubscriber{name: "documents.review-tasks.stage-started", topic: subapp.TopicStageStarted,
			run: func(ctx context.Context, payload []byte) error {
				var ev subapp.StageStarted
				if err := json.Unmarshal(payload, &ev); err != nil {
					return nil
				}
				return tasks.StageStarted(ctx, ev)
			}},
		reviewTaskSubscriber{name: "documents.review-tasks.stage-ended", topic: subapp.TopicStageEnded,
			run: func(ctx context.Context, payload []byte) error {
				var ev subapp.StageEnded
				if err := json.Unmarshal(payload, &ev); err != nil {
					return nil
				}
				return tasks.StageEnded(ctx, ev)
			}},
		reviewTaskSubscriber{name: "documents.review-tasks.status-changed", topic: subapp.TopicStatusChanged,
			run: func(ctx context.Context, payload []byte) error {
				var ev subapp.StatusChanged
				if err := json.Unmarshal(payload, &ev); err != nil {
					return nil
				}
				return tasks.StatusChanged(ctx, ev)
			}},
		reviewTaskSubscriber{name: "documents.confirm-tasks.started", topic: subapp.TopicConfirmStarted,
			run: func(ctx context.Context, payload []byte) error {
				var ev subapp.ConfirmStarted
				if err := json.Unmarshal(payload, &ev); err != nil {
					return nil
				}
				return confirms.Started(ctx, ev)
			}},
		reviewTaskSubscriber{name: "documents.confirm-tasks.ended", topic: subapp.TopicConfirmEnded,
			run: func(ctx context.Context, payload []byte) error {
				var ev subapp.ConfirmEnded
				if err := json.Unmarshal(payload, &ev); err != nil {
					return nil
				}
				return confirms.Ended(ctx, ev)
			}},
	}
}
