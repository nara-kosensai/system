package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/outbox"
)

// TopicShiftPublished はシフトの公開のイベント。旧 Hono（server/src/assign/publication.ts）が書く（SPEC-22 22-FR-42）。
const TopicShiftPublished = "shift.published"

// LegacyPeople は、旧 users.id から人の ID を引く。
type LegacyPeople interface {
	PeopleByLegacyID(ctx context.Context, ids []int32) (map[int32]uuid.UUID, error)
}

// ShiftPublishedSubscriber は、シフトが公開されたとき、予定が変わった人の受信箱に前後の時間と持ち場を入れる。
// 変わらなかった人はイベントに入っていないので、知らせない。
type ShiftPublishedSubscriber struct {
	Svc    *Service
	People LegacyPeople
}

var _ outbox.Subscriber = ShiftPublishedSubscriber{}

// Name は配信済みの記録のキー。変えない。
func (ShiftPublishedSubscriber) Name() string { return "notify.inbox.shift-published" }

// Topic は購読するトピック。
func (ShiftPublishedSubscriber) Topic() string { return TopicShiftPublished }

type shiftAt struct {
	Post     string    `json:"post"`
	StartsAt time.Time `json:"startsAt"`
	EndsAt   time.Time `json:"endsAt"`
}

type shiftPublishedPayload struct {
	Initial    bool   `json:"initial"`
	Department string `json:"department"`
	People     []struct {
		UserID  int32 `json:"userId"`
		Changes []struct {
			Before *shiftAt `json:"before"`
			After  *shiftAt `json:"after"`
		} `json:"changes"`
	} `json:"people"`
}

// Handle は人ごとにお知らせを一件作る。
func (s ShiftPublishedSubscriber) Handle(ctx context.Context, ev outbox.Event) error {
	var p shiftPublishedPayload
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return fmt.Errorf("notify: shift published payload: %w", err)
	}
	ids := make([]int32, 0, len(p.People))
	for _, person := range p.People {
		ids = append(ids, person.UserID)
	}
	people, err := s.People.PeopleByLegacyID(ctx, ids)
	if err != nil {
		return err
	}
	title := "シフトの変更"
	if p.Initial {
		title = "シフトの公開"
	}
	if p.Department != "" {
		title += "（" + p.Department + "）"
	}
	for _, person := range p.People {
		id, ok := people[person.UserID]
		if !ok {
			continue // 公開のあとに消えた人
		}
		lines := make([]string, 0, len(person.Changes))
		for _, c := range person.Changes {
			switch {
			case c.Before != nil && c.After != nil:
				lines = append(lines, "変更："+shiftLine(*c.Before)+" → "+shiftLine(*c.After))
			case c.After != nil && p.Initial:
				lines = append(lines, shiftLine(*c.After))
			case c.After != nil:
				lines = append(lines, "追加："+shiftLine(*c.After))
			case c.Before != nil:
				lines = append(lines, "取消："+shiftLine(*c.Before))
			}
		}
		if _, err := s.Svc.Add(ctx, NewItem{
			PersonID: id,
			Kind:     "notice",
			Title:    title,
			Body:     strings.Join(lines, "\n"),
			Link:     "/staff/shifts/mine",
			Source:   "shift",
		}); err != nil {
			return err
		}
	}
	return nil
}

var shiftZone = time.FixedZone("JST", 9*60*60)

// shiftLine は「11/7 9:00–10:00 受付」の形。
func shiftLine(a shiftAt) string {
	from, to := a.StartsAt.In(shiftZone), a.EndsAt.In(shiftZone)
	return fmt.Sprintf("%s–%s %s", from.Format("1/2 15:04"), to.Format("15:04"), a.Post)
}
