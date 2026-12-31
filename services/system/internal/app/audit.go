package app

import (
	"context"
	"encoding/hex"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/google/wire"
	openapi_types "github.com/oapi-codegen/runtime/types"

	auditpg "github.com/fumikun/hr/libs/go/audit/adapter/out/pg"
	auditapp "github.com/fumikun/hr/libs/go/audit/app"
	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/api"
	"github.com/fumikun/hr/services/system/internal/identity/port"
	notifypg "github.com/fumikun/hr/services/system/internal/notify/adapter/out/pg"
	notifyapp "github.com/fumikun/hr/services/system/internal/notify/app"
	notifydomain "github.com/fumikun/hr/services/system/internal/notify/domain"
)

// AuditSet は操作履歴の閲覧（SPEC-09 09-FR-45）と、連鎖の日次の検証（09-FR-44）の組み立て。
var AuditSet = wire.NewSet(ProvideAuditQuery, ProvideAuditChain, wire.Struct(new(AuditHandler), "*"))

// ProvideAuditQuery は操作履歴の閲覧を組み立てる。
func ProvideAuditQuery(r *tx.PgxRunner) *auditapp.Service {
	return &auditapp.Service{Store: auditpg.NewQueryStore(r)}
}

// AuditHandler は /admin/audit-events・/admin/audit-anchors・/me/audit-events。
type AuditHandler struct {
	Svc *auditapp.Service
}

// ListAuditEvents は管理者の検索。見られるのは admin_since 以降の記録だけ（サービスで絞る）。
func (h *AuditHandler) ListAuditEvents(ctx context.Context, req api.ListAuditEventsRequestObject) (api.ListAuditEventsResponseObject, error) {
	p := port.PrincipalFrom(ctx)
	var since *time.Time
	if p != nil {
		since = p.AdminSince
	}
	q := auditapp.Search{}
	if v := req.Params.Action; v != nil {
		q.Action = *v
	}
	if v := req.Params.ResourceKind; v != nil {
		q.ResourceKind = *v
	}
	if v := req.Params.ResourceId; v != nil {
		q.ResourceID = *v
	}
	if v := req.Params.ActorId; v != nil {
		id := uuid.UUID(*v)
		q.Actor = &id
	}
	q.From, q.To = req.Params.From, req.Params.To
	if v := req.Params.Before; v != nil {
		q.Before = *v
	}
	if v := req.Params.Limit; v != nil {
		q.Limit = *v
	}
	evs, err := h.Svc.Search(ctx, since, q)
	if err != nil {
		return nil, err
	}
	return api.ListAuditEvents200JSONResponse(auditPage(evs, auditapp.Limit(q.Limit))), nil
}

// ListMyAuditEvents は本人に関する記録。
func (h *AuditHandler) ListMyAuditEvents(ctx context.Context, req api.ListMyAuditEventsRequestObject) (api.ListMyAuditEventsResponseObject, error) {
	p := port.PrincipalFrom(ctx)
	limit := 0
	if v := req.Params.Limit; v != nil {
		limit = *v
	}
	var before int64
	if v := req.Params.Before; v != nil {
		before = *v
	}
	evs, err := h.Svc.Mine(ctx, p.PersonID, before, limit)
	if err != nil {
		return nil, err
	}
	return api.ListMyAuditEvents200JSONResponse(auditPage(evs, auditapp.Limit(limit))), nil
}

// ListAuditAnchors は日次の検証の記録。
func (h *AuditHandler) ListAuditAnchors(ctx context.Context, _ api.ListAuditAnchorsRequestObject) (api.ListAuditAnchorsResponseObject, error) {
	as, err := h.Svc.Anchors(ctx)
	if err != nil {
		return nil, err
	}
	out := api.ListAuditAnchors200JSONResponse{}
	for _, a := range as {
		out = append(out, api.AuditAnchor{Day: openapi_types.Date{Time: a.Day}, LastSeq: a.LastSeq, LastHash: hex.EncodeToString(a.LastHash),
			VerifiedAt: a.VerifiedAt, Ok: a.OK, ExportedAt: a.ExportedAt})
	}
	return out, nil
}

// auditPage は一ページを返す。件数が上限いっぱいなら、続きのカーソル（最後の seq）を付ける。
func auditPage(evs []auditapp.Event, limit int) api.AuditEventPage {
	out := api.AuditEventPage{Items: make([]api.AuditEvent, 0, len(evs))}
	for _, e := range evs {
		it := api.AuditEvent{Seq: e.Seq, Id: e.ID, At: e.At, Action: e.Action, Result: api.AuditEventResult(e.Result)}
		if e.ActorPersonID != "" {
			id, _ := uuid.Parse(e.ActorPersonID)
			pid := openapi_types.UUID(id)
			it.ActorPersonId = &pid
		}
		if e.ActorName != "" {
			it.ActorName = &e.ActorName
		}
		if e.ResourceKind != "" {
			it.ResourceKind = &e.ResourceKind
		}
		if e.ResourceID != "" {
			it.ResourceId = &e.ResourceID
		}
		if e.Reason != "" {
			it.Reason = &e.Reason
		}
		if e.RequestID != "" {
			it.RequestId = &e.RequestID
		}
		if e.Changes != nil {
			c := e.Changes
			it.Changes = &c
		}
		out.Items = append(out.Items, it)
	}
	if len(evs) == limit && len(evs) > 0 {
		next := evs[len(evs)-1].Seq
		out.NextBefore = &next
	}
	return out
}

// ProvideAuditChain は連鎖の日次の検証を組み立てる（09-FR-44）。
func ProvideAuditChain(r *tx.PgxRunner, inbox *notifyapp.Service, c clock.Clock, log *slog.Logger) *AuditChainJob {
	return &AuditChainJob{
		Verifier: auditpg.NewVerifier(r),
		Anchors:  auditpg.NewAnchorStore(r),
		Inbox:    inbox,
		// 管理者の一覧は、消去の予告と同じ読み口を使う
		Admins: notifypg.NewRetentionNoticeStore(r),
		Now:    c.Now,
		Log:    log,
	}
}

// AdminLister は有効な管理者の人 id を返す。
type AdminLister interface {
	Admins(ctx context.Context) ([]uuid.UUID, error)
}

// AuditChainJob は連鎖を検証し、その日の記録を書く。不一致なら管理者全員の受信箱に知らせる。
type AuditChainJob struct {
	Verifier *auditpg.Verifier
	Anchors  *auditpg.AnchorStore
	Inbox    *notifyapp.Service
	Admins   AdminLister
	Now      func() time.Time
	Log      *slog.Logger
}

// auditVerifyHour は検証を動かす時刻（日本時間の4時。消去（3時）のあと）。
const auditVerifyHour = 4

// RunOnce は今日の分を検証し、記録する。
func (j *AuditChainJob) RunOnce(ctx context.Context) error {
	now := j.Now()
	res, err := j.Verifier.Verify(ctx, now)
	if err != nil {
		return err
	}
	y, m, d := now.In(notifydomain.JST).Date()
	day := time.Date(y, m, d, 0, 0, 0, 0, notifydomain.JST)
	// TODO(09-FR-44): 外部の WORM バケットへの書き出しは、オブジェクトストレージを用意してから足す。書けたら exported_at を入れる。
	if err := j.Anchors.Save(ctx, auditport.Anchor{Day: day, LastSeq: res.LastSeq, LastHash: res.LastHash, VerifiedAt: now, OK: res.OK}); err != nil {
		return err
	}
	if res.OK {
		return nil
	}
	j.Log.ErrorContext(ctx, "audit: 操作履歴の連鎖が合いません", "firstBadSeq", res.FirstBadSeq)
	admins, err := j.Admins.Admins(ctx)
	if err != nil {
		return err
	}
	body := fmt.Sprintf("操作履歴の %d 件目で連鎖が不一致。データベースが直接書き換えられた可能性があります。", res.FirstBadSeq)
	var first error
	for _, admin := range admins {
		// 大事な項目（優先度 1）として送る
		if _, err := j.Inbox.Add(ctx, notifyapp.NewItem{PersonID: admin, Kind: notifydomain.KindNotice, Title: "操作履歴の検証に失敗",
			Body: body, Priority: 1, Source: "audit"}); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// auditDailyWorker は毎朝4時（日本時間）に、連鎖を検証する（09-FR-44）。
func auditDailyWorker(job *AuditChainJob, log *slog.Logger, c clock.Clock) func(context.Context) {
	return func(ctx context.Context) {
		for {
			now := c.Now().In(notifydomain.JST)
			next := time.Date(now.Year(), now.Month(), now.Day(), auditVerifyHour, 0, 0, 0, notifydomain.JST)
			if !next.After(now) {
				next = next.AddDate(0, 0, 1)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(next.Sub(now)):
			}
			if err := job.RunOnce(ctx); err != nil && ctx.Err() == nil {
				log.ErrorContext(ctx, "audit: 連鎖の検証", "err", err)
			}
		}
	}
}
