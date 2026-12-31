package app

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/outbox"
)

// TopicParticipationStopped は directory が出す「参加が停止・不採択になった」イベント（10-FR-32）。
// 名前は directory 側の定数と同じ値にする（モジュールをまたいで import しないため）。
const TopicParticipationStopped = "directory.participation.stopped"

// TopicParticipationReady は directory が出す「参加が出展可になった」イベント（10-FR-32）。
const TopicParticipationReady = "directory.participation.ready"

// Recipients は、参加の代表者の人の ID を返す（通知を届ける先）。
type Recipients interface {
	RepresentativesOf(ctx context.Context, participationID uuid.UUID) ([]uuid.UUID, error)
}

// StoppedSubscriber は、参加が停止・不採択になったとき、代表者の受信箱にお知らせを入れる（12-FR-02）。
// 配信は outbox が1回だけにする（同じイベントを二度入れない）。
type StoppedSubscriber struct {
	Svc        *Service
	Recipients Recipients
}

var _ outbox.Subscriber = StoppedSubscriber{}

// Name は配信済みの記録のキー。変えない。
func (StoppedSubscriber) Name() string { return "notify.inbox.participation-stopped" }

// Topic は購読するトピック。
func (StoppedSubscriber) Topic() string { return TopicParticipationStopped }

type stoppedPayload struct {
	ParticipationID uuid.UUID `json:"participationId"`
	Status          string    `json:"status"`
	Reason          string    `json:"reason"`
}

// Handle は代表者ごとにお知らせを一件ずつ作る。
func (s StoppedSubscriber) Handle(ctx context.Context, ev outbox.Event) error {
	var p stoppedPayload
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return fmt.Errorf("notify: stopped payload: %w", err)
	}
	reps, err := s.Recipients.RepresentativesOf(ctx, p.ParticipationID)
	if err != nil {
		return err
	}
	title := "参加が停止されました"
	if p.Status == "rejected" {
		title = "参加が不採択になりました"
	}
	for _, person := range reps {
		if _, err := s.Svc.Add(ctx, NewItem{
			PersonID: person,
			Kind:     "notice",
			Title:    title,
			Body:     p.Reason,
			Link:     fmt.Sprintf("/participations/%s", p.ParticipationID),
			Source:   "directory",
		}); err != nil {
			return err
		}
	}
	return nil
}

// ReadySubscriber は、参加が出展可になったとき、代表者の受信箱にお知らせを入れる（10-FR-32）。
type ReadySubscriber struct {
	Svc        *Service
	Recipients Recipients
}

var _ outbox.Subscriber = ReadySubscriber{}

// Name は配信済みの記録のキー。変えない。
func (ReadySubscriber) Name() string { return "notify.inbox.participation-ready" }

// Topic は購読するトピック。
func (ReadySubscriber) Topic() string { return TopicParticipationReady }

// Handle は代表者ごとにお知らせを一件ずつ作る。
func (s ReadySubscriber) Handle(ctx context.Context, ev outbox.Event) error {
	var p stoppedPayload
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return fmt.Errorf("notify: ready payload: %w", err)
	}
	reps, err := s.Recipients.RepresentativesOf(ctx, p.ParticipationID)
	if err != nil {
		return err
	}
	for _, person := range reps {
		if _, err := s.Svc.Add(ctx, NewItem{PersonID: person, Kind: "notice", Title: "出展可になりました",
			Link: fmt.Sprintf("/participations/%s", p.ParticipationID), Source: "directory"}); err != nil {
			return err
		}
	}
	return nil
}
