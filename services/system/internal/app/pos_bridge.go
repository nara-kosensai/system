package app

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/outbox"
	"github.com/fumikun/hr/libs/go/platform/tx"
	dirapp "github.com/fumikun/hr/services/system/internal/directory/app"
	dirdomain "github.com/fumikun/hr/services/system/internal/directory/domain"
	notifyapp "github.com/fumikun/hr/services/system/internal/notify/app"
	notifydomain "github.com/fumikun/hr/services/system/internal/notify/domain"
)

// POS（模擬店のレジ。services/pos）は別のプロセスで、DB と outbox の表は共用（SPEC-21 3-0a）。
// pos. で始まるイベントは POS が、ほかは KOS が配る。ここは、その間をつなぐ購読者だけを持つ。

// posTopicPrefix は、POS のプロセスが配るイベントのトピックの頭（services/pos の topicPrefix と同じ値）。
const posTopicPrefix = "pos."

// topicPosParticipationSuspended は、参加が停止になったことを POS に伝えるイベント（payload は {"participationId"}）。
const topicPosParticipationSuspended = posTopicPrefix + "participation.suspended"

// posSuspendedRelay は、参加の停止を POS に中継する（POS が店舗を休止にする。21-FR-75）。
// 不採択は中継しない（停止だけ。代表者への通知は notify の購読者が送る）。
type posSuspendedRelay struct{ ob outbox.Publisher }

// Name は配信済みの記録のキー。POS が KOS の中にあったときの購読者と同じ名前（切り替えをまたいで二度動かさない）。
func (posSuspendedRelay) Name() string  { return "pos.pause-on-suspended" }
func (posSuspendedRelay) Topic() string { return dirapp.TopicParticipationStopped }

func (s posSuspendedRelay) Handle(ctx context.Context, ev outbox.Event) error {
	var p struct {
		ParticipationID uuid.UUID        `json:"participationId"`
		Status          dirdomain.Status `json:"status"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil || p.ParticipationID == uuid.Nil {
		return nil // 壊れたイベントは捨てる
	}
	if p.Status != dirdomain.Suspended {
		return nil
	}
	return s.ob.Publish(ctx, topicPosParticipationSuspended, p.ParticipationID, map[string]string{"participationId": p.ParticipationID.String()})
}

// topicPosNotice は、POS の委員会のお知らせを受信箱に入れる頼み（POS が出す。21-FR-74）。
const topicPosNotice = "notify.pos-notice"

// posNoticeSubscriber は、委員会のお知らせを店舗の担当の受信箱に入れる（SPEC-12。種類は お知らせ・Source は pos）。
// 配信は outbox が1回だけにし、宛先の全員の分を同じトランザクションで入れる（一部だけ入ることはない）。
type posNoticeSubscriber struct{ svc *notifyapp.Service }

func (posNoticeSubscriber) Name() string  { return "notify.inbox.pos-notice" }
func (posNoticeSubscriber) Topic() string { return topicPosNotice }

func (s posNoticeSubscriber) Handle(ctx context.Context, ev outbox.Event) error {
	var p struct {
		People []uuid.UUID `json:"people"`
		Title  string      `json:"title"`
		Body   string      `json:"body"`
		Link   string      `json:"link"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return fmt.Errorf("notify: pos-notice payload: %w", err)
	}
	return tx.Bypass(ctx, func(ctx context.Context) error {
		for _, person := range p.People {
			if _, err := s.svc.Add(ctx, notifyapp.NewItem{PersonID: person, Kind: notifydomain.KindNotice, Title: p.Title, Body: p.Body,
				Link: p.Link, Source: "pos"}); err != nil {
				return err
			}
		}
		return nil
	})
}
