package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/google/wire"
	openapi_types "github.com/oapi-codegen/runtime/types"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/libs/go/platform/webpush"
	"github.com/fumikun/hr/services/system/internal/api"
	"github.com/fumikun/hr/services/system/internal/identity/port"
	"github.com/fumikun/hr/services/system/internal/notify/adapter/out/pg"
	notifyapp "github.com/fumikun/hr/services/system/internal/notify/app"
	notifydomain "github.com/fumikun/hr/services/system/internal/notify/domain"
)

// NotifySet は受信箱（SPEC-12）の Provider。
var NotifySet = wire.NewSet(
	ProvideNotify,
	ProvideNotifySender,
	ProvideReminders,
	ProvideStageAlerts,
	ProvideInboxPushKey,
	ProvideCalendar,
	ProvideAnnouncements,
	wire.Struct(new(NotifyHandler), "*"),
)

// ProvideNotify は受信箱のユースケースを組み立てる。
func ProvideNotify(r *tx.PgxRunner, c clock.Clock) *notifyapp.Service {
	return &notifyapp.Service{Store: pg.NewStore(r), Now: c.Now}
}

// NotifyHandler は /api/v1/inbox（自分の受信箱）。
type NotifyHandler struct {
	Svc      *notifyapp.Service
	PushKey  InboxPushKey
	Calendar *notifyapp.CalendarService
	Announce *notifyapp.Announcements
	Audit    auditport.Recorder
	Log      *slog.Logger
}

// ProvideAnnouncements は一斉配信（12-FR-30・31）を組み立てる。
func ProvideAnnouncements(r *tx.PgxRunner, svc *notifyapp.Service, c clock.Clock) *notifyapp.Announcements {
	return &notifyapp.Announcements{Store: pg.NewAnnounceStore(r), Inbox: svc, Now: c.Now}
}

// ProvideCalendar は休業日の表（12-FR-22）を組み立てる。
func ProvideCalendar(r *tx.PgxRunner) *notifyapp.CalendarService {
	return &notifyapp.CalendarService{Store: pg.NewCalendarStore(r)}
}

// notifyProblem は受信箱のエラーを応答に対応させる（problemOf から呼ぶ）。
func notifyProblem(err error) (status int, typ, title string, ok bool) {
	switch {
	case errors.Is(err, notifydomain.ErrInvalidItem):
		return http.StatusBadRequest, "invalid-item", "invalid inbox item", true
	case errors.Is(err, notifydomain.ErrInvalidAnnouncement):
		return http.StatusBadRequest, "invalid-announcement", "invalid announcement", true
	case errors.Is(err, notifydomain.ErrInvalidAttachment):
		return http.StatusBadRequest, "invalid-attachment", "invalid attachment", true
	case errors.Is(err, notifydomain.ErrAnnouncementNotAllowed):
		return http.StatusForbidden, "announcement-not-allowed", "announcement not allowed", true
	case errors.Is(err, notifydomain.ErrAnnouncementNotScheduled):
		return http.StatusConflict, "announcement-not-scheduled", "announcement not scheduled", true
	case errors.Is(err, notifydomain.ErrInvalidCalendar):
		return http.StatusBadRequest, "invalid-business-calendar", "invalid business calendar", true
	case errors.Is(err, notifydomain.ErrNotFound):
		return http.StatusNotFound, "not-found", "not found", true
	}
	return 0, "", "", false
}

// noticeAttachments はお知らせの添付を応答の形にする。添付がなければ nil（項目ごと省く）。
func noticeAttachments(list []notifyapp.Attachment) *[]api.NoticeAttachment {
	if len(list) == 0 {
		return nil
	}
	out := make([]api.NoticeAttachment, 0, len(list))
	for _, a := range list {
		out = append(out, api.NoticeAttachment{Id: a.ID, Kind: api.NoticeAttachmentKind(a.Kind), Name: a.Name, Size: a.Size})
	}
	return &out
}

func inboxItemOut(it notifyapp.Item) api.InboxItem {
	out := api.InboxItem{Id: it.ID, Kind: api.InboxItemKind(it.Kind), Title: it.Title, Body: it.Body, Link: it.Link,
		Priority: it.Priority, Source: it.Source, CreatedAt: it.CreatedAt, Read: it.ReadAt != nil, Done: it.DoneAt != nil,
		Attachments: noticeAttachments(it.Attachments)}
	if it.DueAt != nil {
		d := *it.DueAt
		out.DueAt = &d
	}
	return out
}

// ListInbox は自分の受信箱を返す（12-FR-04）。
func (h *NotifyHandler) ListInbox(ctx context.Context, req api.ListInboxRequestObject) (api.ListInboxResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("notify: not authenticated")
	}
	f := notifyapp.Filter{}
	if req.Params.Kind != nil {
		f.Kind = string(*req.Params.Kind)
	}
	if req.Params.Unread != nil {
		f.UnreadOnly = *req.Params.Unread
	}
	items, err := h.Svc.List(ctx, by.PersonID, f)
	if err != nil {
		return nil, err
	}
	out := make(api.ListInbox200JSONResponse, 0, len(items))
	for _, it := range items {
		out = append(out, inboxItemOut(it))
	}
	return out, nil
}

// MarkInboxRead は項目を既読にする。
func (h *NotifyHandler) MarkInboxRead(ctx context.Context, req api.MarkInboxReadRequestObject) (api.MarkInboxReadResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("notify: not authenticated")
	}
	if err := h.Svc.MarkRead(ctx, by.PersonID, req.Id); err != nil {
		return nil, err
	}
	return api.MarkInboxRead204Response{}, nil
}

// InboxCount は未読と未完了のやることの数を返す（12-FR-05）。
func (h *NotifyHandler) InboxCount(ctx context.Context, req api.InboxCountRequestObject) (api.InboxCountResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("notify: not authenticated")
	}
	c, err := h.Svc.Count(ctx, by.PersonID)
	if err != nil {
		return nil, err
	}
	return api.InboxCount200JSONResponse{Unread: c.Unread, OpenTodos: c.OpenTodos}, nil
}

// logMailer は本番の送信先が決まるまでの送信口。宛先は記録しない（個人情報）。送ったことだけを残す。
type logMailer struct{ log *slog.Logger }

func (m logMailer) Send(ctx context.Context, _, subject, _ string) error {
	m.log.InfoContext(ctx, "notify: mail (stub, not sent)", "subject", subject)
	return nil
}

// ProvideNotifySender はメールと Web Push を送る処理を組み立てる。メールの送信口は差し替え可能（今は stub）。
func ProvideNotifySender(r *tx.PgxRunner, c clock.Clock, log *slog.Logger, cfg *config.Config) (*notifyapp.Sender, error) {
	s := &notifyapp.Sender{Store: pg.NewStore(r), Mail: logMailer{log: log}, Now: c.Now}
	// VAPID の鍵（WEBPUSH_VAPID_PRIVATE_KEY）がなければ Push は使えない（pos と同じ）
	if cfg.WebPushKey != "" {
		w, err := webpush.NewSender(cfg.WebPushKey, cfg.WebPushSubject)
		if err != nil {
			return nil, err
		}
		s.Push = inboxPush{s: w}
	}
	return s, nil
}

// ProvideReminders は締切の督促（12-FR-20）を組み立てる。
func ProvideReminders(r *tx.PgxRunner, svc *notifyapp.Service, c clock.Clock) *notifyapp.Reminders {
	return &notifyapp.Reminders{Store: pg.NewReminderStore(r), Inbox: svc, Now: c.Now}
}

// ProvideStageAlerts は審査プロセスの期限の通知（12-FR-21）を組み立てる。
func ProvideStageAlerts(r *tx.PgxRunner, svc *notifyapp.Service, c clock.Clock) *notifyapp.StageAlerts {
	return &notifyapp.StageAlerts{Store: pg.NewStageStore(r), Inbox: svc, Calendar: pg.NewCalendarStore(r), Now: c.Now}
}

// notifyDailyHour は督促を送る時刻（日本時間の朝8時・12-FR-23）。
const notifyDailyHour = 8

// notifyDailyWorker は毎朝8時（日本時間）に、締切の督促と審査プロセスの期限を確かめる（12-FR-23）。
// 同じ日に何度動いても、記録で同じ督促は一度だけになる。
func notifyDailyWorker(rem *notifyapp.Reminders, stages *notifyapp.StageAlerts, log *slog.Logger, c clock.Clock) func(context.Context) {
	return func(ctx context.Context) {
		for {
			now := c.Now().In(notifydomain.JST)
			next := time.Date(now.Year(), now.Month(), now.Day(), notifyDailyHour, 0, 0, 0, notifydomain.JST)
			if !next.After(now) {
				next = next.AddDate(0, 0, 1)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(next.Sub(now)):
			}
			if n, err := rem.RunDaily(ctx); err != nil && ctx.Err() == nil {
				log.ErrorContext(ctx, "notify: reminders", "err", err, "sent", n)
			}
			if n, err := stages.RunDaily(ctx); err != nil && ctx.Err() == nil {
				log.ErrorContext(ctx, "notify: stage alerts", "err", err, "sent", n)
			}
		}
	}
}

// notifyAnnounceWorker は、送る時刻が来たお知らせの予約を送る（12-FR-32）。間隔ごとに確かめる。
func notifyAnnounceWorker(a *notifyapp.Announcements, log *slog.Logger, interval time.Duration) func(context.Context) {
	return func(ctx context.Context) {
		for {
			if n, err := a.SendDue(ctx); err != nil && ctx.Err() == nil {
				log.ErrorContext(ctx, "notify: scheduled announcements", "err", err, "sent", n)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(interval):
			}
		}
	}
}

// notifyMailWorker は保留中のメールを送り続ける（12-FR-11。失敗は指数バックオフ）。
func notifyMailWorker(s *notifyapp.Sender, log *slog.Logger, interval time.Duration) func(context.Context) {
	return func(ctx context.Context) {
		for {
			n, err := s.DeliverDue(ctx, 20)
			if err != nil && ctx.Err() == nil {
				log.ErrorContext(ctx, "notify: deliver mail", "err", err)
			}
			if n > 0 {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(interval):
			}
		}
	}
}

// SubscribeInboxPush は、この端末の Web Push の購読を登録する（12-FR-13）。
func (h *NotifyHandler) SubscribeInboxPush(ctx context.Context, req api.SubscribeInboxPushRequestObject) (api.SubscribeInboxPushResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("notify: not authenticated")
	}
	if err := h.Svc.Subscribe(ctx, by.PersonID, notifyapp.Subscription{Endpoint: req.Body.Endpoint, P256dh: req.Body.P256dh, Auth: req.Body.Auth}); err != nil {
		return nil, err
	}
	return api.SubscribeInboxPush204Response{}, nil
}

// RemoveInboxPush は、この端末の Web Push の購読を消す。
func (h *NotifyHandler) RemoveInboxPush(ctx context.Context, req api.RemoveInboxPushRequestObject) (api.RemoveInboxPushResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("notify: not authenticated")
	}
	if err := h.Svc.Unsubscribe(ctx, by.PersonID, req.Body.Endpoint); err != nil {
		return nil, err
	}
	return api.RemoveInboxPush204Response{}, nil
}

// inboxPush は Web Push の送信口を、受信箱の口に合わせる。
type inboxPush struct{ s *webpush.Sender }

func (p inboxPush) Push(ctx context.Context, sub notifyapp.Subscription, payload []byte) error {
	err := p.s.Send(ctx, webpush.Subscription{Endpoint: sub.Endpoint, P256dh: sub.P256dh, Auth: sub.Auth}, payload,
		webpush.Options{TTL: time.Hour, Urgency: "normal"})
	if errors.Is(err, webpush.ErrGone) || errors.Is(err, webpush.ErrEndpoint) || errors.Is(err, webpush.ErrKeys) {
		return notifyapp.ErrPushGone
	}
	return err
}

// InboxPushKey は Web Push の公開鍵（VAPID）。鍵がなければ空。
type InboxPushKey string

// ProvideInboxPushKey は公開鍵を、秘密鍵から作る（ブラウザの購読に渡す）。
func ProvideInboxPushKey(cfg *config.Config) (InboxPushKey, error) {
	if cfg.WebPushKey == "" {
		return "", nil
	}
	w, err := webpush.NewSender(cfg.WebPushKey, cfg.WebPushSubject)
	if err != nil {
		return "", err
	}
	return InboxPushKey(w.PublicKey()), nil
}

// GetInboxPushKey は Web Push の公開鍵を返す（12-FR-13）。
func (h *NotifyHandler) GetInboxPushKey(ctx context.Context, _ api.GetInboxPushKeyRequestObject) (api.GetInboxPushKeyResponseObject, error) {
	if by := port.PrincipalFrom(ctx); by == nil {
		return nil, errors.New("notify: not authenticated")
	}
	return api.GetInboxPushKey200JSONResponse{PublicKey: string(h.PushKey)}, nil
}

// StreamInbox は受信箱の件数の変化を SSE で流す（12-FR-06）。
func (h *NotifyHandler) StreamInbox(ctx context.Context, _ api.StreamInboxRequestObject) (api.StreamInboxResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("notify: not authenticated")
	}
	return inboxStream{ctx: ctx, svc: h.Svc, person: by.PersonID}, nil
}

// inboxStream は受信箱の件数を、変わったときだけ送る。件数は5秒ごとに確かめる（サーバー内で。複数の台でも動く）。
type inboxStream struct {
	ctx    context.Context
	svc    *notifyapp.Service
	person uuid.UUID
}

// inboxPing は接続を保つための空行の間隔（プロキシの無通信の切断より短く）。
var inboxPing = 25 * time.Second

// inboxCheck は件数を確かめる間隔。
var inboxCheck = 5 * time.Second

func (s inboxStream) VisitStreamInboxResponse(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	if _, err := fmt.Fprint(w, "retry: 3000\n\n"); err != nil {
		return nil
	}
	var last *notifyapp.Counts
	check := func() error {
		c, err := s.svc.Count(s.ctx, s.person)
		if err != nil {
			return err
		}
		if last != nil && *last == c {
			return nil
		}
		last = &c
		b, err := json.Marshal(map[string]int{"unread": c.Unread, "openTodos": c.OpenTodos})
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "event: count\ndata: %s\n\n", b); err != nil {
			return err
		}
		return rc.Flush()
	}
	if err := check(); err != nil {
		return nil
	}
	tick := time.NewTicker(inboxCheck)
	defer tick.Stop()
	ping := time.NewTicker(inboxPing)
	defer ping.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return nil
		case <-tick.C:
			if err := check(); err != nil && s.ctx.Err() == nil {
				return nil
			}
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return nil
			}
			if err := rc.Flush(); err != nil {
				return nil
			}
		}
	}
}

// GetInboxPrefs は受信箱の経路の設定を返す（12-FR-10）。
func (h *NotifyHandler) GetInboxPrefs(ctx context.Context, _ api.GetInboxPrefsRequestObject) (api.GetInboxPrefsResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("notify: not authenticated")
	}
	p, err := h.Svc.GetPrefs(ctx, by.PersonID)
	if err != nil {
		return nil, err
	}
	return api.GetInboxPrefs200JSONResponse{Email: p.Email, Push: p.Push}, nil
}

// SetInboxPrefs は受信箱の経路の設定を変える（12-FR-10）。
func (h *NotifyHandler) SetInboxPrefs(ctx context.Context, req api.SetInboxPrefsRequestObject) (api.SetInboxPrefsResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("notify: not authenticated")
	}
	if err := h.Svc.SetPrefs(ctx, by.PersonID, notifyapp.Prefs{Email: req.Body.Email, Push: req.Body.Push}); err != nil {
		return nil, err
	}
	return api.SetInboxPrefs204Response{}, nil
}

// GetBusinessCalendar は期間の休業日の表を返す（12-FR-22。管理者だけ）。
func (h *NotifyHandler) GetBusinessCalendar(ctx context.Context, req api.GetBusinessCalendarRequestObject) (api.GetBusinessCalendarResponseObject, error) {
	days, err := h.Calendar.List(ctx, req.Params.From.Time, req.Params.To.Time)
	if err != nil {
		return nil, err
	}
	out := api.GetBusinessCalendar200JSONResponse{Days: make([]api.BusinessCalendarDay, 0, len(days))}
	for _, d := range days {
		out.Days = append(out.Days, api.BusinessCalendarDay{Day: openapi_types.Date{Time: d.Day}, IsHoliday: d.IsHoliday, Note: d.Note})
	}
	return out, nil
}

// SetBusinessCalendar は休業日を書く（12-FR-22。管理者だけ）。
func (h *NotifyHandler) SetBusinessCalendar(ctx context.Context, req api.SetBusinessCalendarRequestObject) (api.SetBusinessCalendarResponseObject, error) {
	days := make([]notifyapp.CalendarDay, 0, len(req.Body.Days))
	for _, d := range req.Body.Days {
		days = append(days, notifyapp.CalendarDay{Day: d.Day.Time, IsHoliday: d.IsHoliday, Note: d.Note})
	}
	if err := h.Calendar.Set(ctx, days); err != nil {
		return nil, err
	}
	return api.SetBusinessCalendar204Response{}, nil
}

// SendAnnouncement はお知らせを一斉に送る（12-FR-30・31）。送った記録は操作履歴にも残す。
func (h *NotifyHandler) SendAnnouncement(ctx context.Context, req api.SendAnnouncementRequestObject) (api.SendAnnouncementResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("notify: not authenticated")
	}
	targets := make([]notifydomain.Target, 0, len(req.Body.Targets))
	for _, t := range req.Body.Targets {
		d := notifydomain.Target{Kind: string(t.Kind)}
		if t.ParticipationKind != nil {
			d.ParticipationKind = string(*t.ParticipationKind)
		}
		if t.ParticipationIds != nil {
			for _, id := range *t.ParticipationIds {
				d.ParticipationIDs = append(d.ParticipationIDs, id.String())
			}
		}
		if t.OrganizationId != nil {
			d.OrganizationID = t.OrganizationId.String()
		}
		if t.Role != nil {
			d.Role = string(*t.Role)
		}
		if t.Conditions != nil {
			for _, c := range *t.Conditions {
				d.Conditions = append(d.Conditions, notifydomain.Condition{Key: c.Key, Values: c.Values})
			}
		}
		targets = append(targets, d)
	}
	in := notifyapp.SendInput{FiscalYearID: req.Body.FiscalYearId, Title: req.Body.Title, Targets: targets, ScheduledAt: req.Body.ScheduledAt, DryRun: req.Body.DryRun}
	if req.Body.Body != nil {
		in.Body = *req.Body.Body
	}
	if req.Body.FileIds != nil {
		for _, id := range *req.Body.FileIds {
			in.FileIDs = append(in.FileIDs, uuid.UUID(id))
		}
	}
	if req.Body.Link != nil {
		in.Link = *req.Body.Link
	}
	id, n, err := h.Announce.Send(ctx, notifyapp.Actor{PersonID: by.PersonID, IsAdmin: by.IsAdmin}, in)
	if err != nil {
		return nil, err
	}
	out := api.SendAnnouncement200JSONResponse{RecipientCount: n}
	if id != nil {
		out.AnnouncementId = id
		action := "notify.announcement.send"
		if req.Body.ScheduledAt != nil {
			action = "notify.announcement.schedule"
		}
		changes := map[string]any{"recipientCount": n}
		if len(in.FileIDs) > 0 {
			changes["fileCount"] = len(in.FileIDs)
		}
		h.recordAnnouncement(ctx, by, action, *id, changes)
	}
	return out, nil
}

// CancelAnnouncement は予約した配信を取り消す（12-FR-32）。取り消しも操作履歴に残す。
func (h *NotifyHandler) CancelAnnouncement(ctx context.Context, req api.CancelAnnouncementRequestObject) (api.CancelAnnouncementResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("notify: not authenticated")
	}
	if err := h.Announce.Cancel(ctx, notifyapp.Actor{PersonID: by.PersonID, IsAdmin: by.IsAdmin}, req.Id); err != nil {
		return nil, err
	}
	h.recordAnnouncement(ctx, by, "notify.announcement.cancel", req.Id, nil)
	return api.CancelAnnouncement204Response{}, nil
}

// ListAnnouncementRecipients は配信の宛先と既読を返す（12-FR-33。送った人と管理者だけ）。
func (h *NotifyHandler) ListAnnouncementRecipients(ctx context.Context, req api.ListAnnouncementRecipientsRequestObject) (api.ListAnnouncementRecipientsResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("notify: not authenticated")
	}
	list, err := h.Announce.Recipients(ctx, notifyapp.Actor{PersonID: by.PersonID, IsAdmin: by.IsAdmin}, req.Id)
	if err != nil {
		return nil, err
	}
	out := api.ListAnnouncementRecipients200JSONResponse{Items: make([]api.AnnouncementRecipient, 0, len(list))}
	for _, r := range list {
		parts := r.Participations
		if parts == nil {
			parts = []string{}
		}
		out.Items = append(out.Items, api.AnnouncementRecipient{DisplayName: r.DisplayName, Read: r.Read, Participations: parts})
	}
	return out, nil
}

// ListAnnouncementTargetOptions は配信とフォームの対象の選択肢を返す（スタッフと管理者だけ）。
func (h *NotifyHandler) ListAnnouncementTargetOptions(ctx context.Context, req api.ListAnnouncementTargetOptionsRequestObject) (api.ListAnnouncementTargetOptionsResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("notify: not authenticated")
	}
	o, err := h.Announce.TargetOptions(ctx, notifyapp.Actor{PersonID: by.PersonID, IsAdmin: by.IsAdmin}, req.Params.FiscalYearId)
	if err != nil {
		return nil, err
	}
	out := api.ListAnnouncementTargetOptions200JSONResponse{
		Participations: make([]api.TargetParticipation, 0, len(o.Participations)),
		Fields:         make([]api.TargetField, 0, len(o.Fields)),
	}
	for _, p := range o.Participations {
		out.Participations = append(out.Participations, api.TargetParticipation{Id: p.ID, Kind: api.TargetParticipationKind(p.Kind), Name: p.Name, OrganizationName: p.OrganizationName})
	}
	for _, f := range o.Fields {
		tf := api.TargetField{Kind: api.TargetFieldKind(f.Kind), Key: f.Key, Title: f.Title, Options: make([]struct {
			Label string `json:"label"`
			Value string `json:"value"`
		}, 0, len(f.Options))}
		for _, op := range f.Options {
			tf.Options = append(tf.Options, struct {
				Label string `json:"label"`
				Value string `json:"value"`
			}{Label: op.Label, Value: op.Value})
		}
		out.Fields = append(out.Fields, tf)
	}
	return out, nil
}

// recordAnnouncement は一斉配信（送る・予約・取り消し）を操作履歴に残す。送信の後の記録なので、失敗はログに残すだけにする。
func (h *NotifyHandler) recordAnnouncement(ctx context.Context, by *port.Principal, action string, id uuid.UUID, changes map[string]any) {
	e := auditport.Event{
		ActorPersonID:  by.PersonID,
		ActorSessionID: by.SessionID,
		Action:         action,
		ResourceKind:   "announcement",
		ResourceID:     id.String(),
		Result:         "success",
		RequestID:      httpx.RequestID(ctx),
		Changes:        changes,
	}
	if err := h.Audit.Record(ctx, e); err != nil && h.Log != nil {
		h.Log.ErrorContext(ctx, "お知らせの操作を操作履歴に記録できませんでした", "err", err)
	}
}

// ListAnnouncements は年度の一斉配信の履歴を返す（12-FR-31。スタッフと管理者だけ）。
func (h *NotifyHandler) ListAnnouncements(ctx context.Context, req api.ListAnnouncementsRequestObject) (api.ListAnnouncementsResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("notify: not authenticated")
	}
	list, err := h.Announce.History(ctx, notifyapp.Actor{PersonID: by.PersonID, IsAdmin: by.IsAdmin}, req.Params.FiscalYearId)
	if err != nil {
		return nil, err
	}
	out := api.ListAnnouncements200JSONResponse{Items: make([]api.AnnouncementSummary, 0, len(list))}
	for _, a := range list {
		out.Items = append(out.Items, api.AnnouncementSummary{Id: a.ID, Title: a.Title, Body: a.Body, Link: a.Link,
			Status: api.AnnouncementSummaryStatus(a.Status()), RecipientCount: a.RecipientCount, CreatedAt: a.CreatedAt,
			SentAt: a.SentAt, ScheduledAt: a.ScheduledAt, SentBy: a.SentBy, ReadCount: a.ReadCount, CanManage: a.CanManage,
			Attachments: noticeAttachments(a.Attachments)})
	}
	return out, nil
}
