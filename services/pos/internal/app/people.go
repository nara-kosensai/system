package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/outbox"
	"github.com/fumikun/hr/libs/go/rp/principal"
	"github.com/fumikun/hr/services/pos/internal/api"
	posapp "github.com/fumikun/hr/services/pos/internal/pos/app"
	posdomain "github.com/fumikun/hr/services/pos/internal/pos/domain"
)

// 再認証（21-FR-92）。重い操作は KOS と同じ条件（直近 300 秒・パスキーか2段階認証）で確かめる（OpenAPI の x-step-up）。
const posStepUpAge = 300 * time.Second

var posStepUpFactors = []string{"passkey", "totp"}

// posStepUpChallenge は step-up-required の応答の WWW-Authenticate。画面はこれを見て、再認証の経路へ送る。
var posStepUpChallenge = fmt.Sprintf(`StepUp factors="%s", max_age=%d`, "passkey totp", int(posStepUpAge.Seconds()))

// writePOSStepUp は ErrStepUp のときだけ WWW-Authenticate を付ける（応答の本体は posProblem が決める）。
func writePOSStepUp(w http.ResponseWriter, err error) {
	if errors.Is(err, posdomain.ErrStepUp) {
		w.Header().Set("WWW-Authenticate", posStepUpChallenge)
	}
}

// stepUpOK は、いまの人が直近に再認証を済ませたか（Kosensai ID のセッションの auth_time と amr）。
// 端末や判定できないときは false（重い操作は通らない）。
func (h *POSHandler) stepUpOK(ctx context.Context) bool {
	p := principal.PrincipalFrom(ctx)
	if p == nil || h.Ident == nil {
		return false
	}
	ok, err := h.Ident.StepUpSatisfied(ctx, p, posStepUpAge, posStepUpFactors)
	return err == nil && ok
}

// GetPosMe は自分の画面に出す値（名前・委員会・担当の店舗と役割。21-FR-05）。
func (h *POSHandler) GetPosMe(ctx context.Context, _ api.GetPosMeRequestObject) (api.GetPosMeResponseObject, error) {
	m, err := h.Svc.Me(ctx, h.actor(ctx))
	if err != nil {
		return nil, err
	}
	shops := make([]api.PosMyShop, 0, len(m.Shops))
	for _, s := range m.Shops {
		shops = append(shops, api.PosMyShop{Id: s.ID, Name: s.Name, Role: api.PosRole(s.Role)})
	}
	return api.GetPosMe200JSONResponse(api.PosMe{PersonId: m.PersonID, Name: m.Name, Committee: m.Committee, Shops: shops}), nil
}

// ListPosMemberCandidates は担当者の候補（店長・委員会。21-FR-02）。
func (h *POSHandler) ListPosMemberCandidates(ctx context.Context, req api.ListPosMemberCandidatesRequestObject) (api.ListPosMemberCandidatesResponseObject, error) {
	q := ""
	if req.Params.Q != nil {
		q = *req.Params.Q
	}
	cs, err := h.Svc.MemberCandidates(ctx, h.actor(ctx), req.ShopId, q)
	if err != nil {
		return nil, err
	}
	items := make([]api.PosMemberCandidate, 0, len(cs))
	for _, c := range cs {
		items = append(items, api.PosMemberCandidate{PersonId: c.PersonID, Name: c.Name, Email: c.Email, Member: c.Member})
	}
	return api.ListPosMemberCandidates200JSONResponse{Items: items}, nil
}

func posNoticeDTO(n *posapp.Notice) api.PosNotice {
	return api.PosNotice{Id: n.ID, Title: n.Title, Body: n.Body, CreatedAt: n.CreatedAt, Read: n.Read}
}

// ListPosNotices は店舗のお知らせと自分の未読の件数（21-FR-74）。
func (h *POSHandler) ListPosNotices(ctx context.Context, req api.ListPosNoticesRequestObject) (api.ListPosNoticesResponseObject, error) {
	ns, unread, err := h.Svc.Notices(ctx, h.actor(ctx), req.ShopId)
	if err != nil {
		return nil, err
	}
	items := make([]api.PosNotice, 0, len(ns))
	for i := range ns {
		items = append(items, posNoticeDTO(&ns[i]))
	}
	return api.ListPosNotices200JSONResponse{Items: items, Unread: unread}, nil
}

// SendPosNotice は委員会から店舗の担当へお知らせを送る（21-FR-74）。
func (h *POSHandler) SendPosNotice(ctx context.Context, req api.SendPosNoticeRequestObject) (api.SendPosNoticeResponseObject, error) {
	if req.Body == nil {
		return nil, posdomain.ErrInvalid
	}
	n, err := h.Svc.SendNotice(ctx, h.actor(ctx), req.ShopId, req.Body.Title, req.Body.Body)
	if err != nil {
		return nil, err
	}
	return api.SendPosNotice201JSONResponse(posNoticeDTO(n)), nil
}

// MarkPosNoticeRead は自分の分の「読んだ」印をつける。
func (h *POSHandler) MarkPosNoticeRead(ctx context.Context, req api.MarkPosNoticeReadRequestObject) (api.MarkPosNoticeReadResponseObject, error) {
	if err := h.Svc.MarkNoticeRead(ctx, h.actor(ctx), req.ShopId, req.NoticeId); err != nil {
		return nil, err
	}
	return api.MarkPosNoticeRead204Response{}, nil
}

// topicPOSNotice は、委員会のお知らせを KOS の受信箱に入れる頼み（KOS の側の購読者が入れる。SPEC-21 §7）。
// pos. で始まらないので、配るのは KOS のプロセス（outbox の範囲の分け方）。
const topicPOSNotice = "notify.pos-notice"

// noticeOutbox は委員会のお知らせを、SPEC-12 の受信箱へ送る（お知らせの保存と同じトランザクションでイベントを書く）。
// リンクは店舗の画面（POS のホスト）。
type noticeOutbox struct {
	ob     outbox.Publisher
	origin string
}

func (n noticeOutbox) Deliver(ctx context.Context, shop uuid.UUID, people []uuid.UUID, title, body string) error {
	return n.ob.Publish(ctx, topicPOSNotice, shop, map[string]any{
		"people": people, "title": title, "body": body, "link": n.origin + "/shops/" + shop.String()})
}

var _ posapp.NoticeInbox = noticeOutbox{}
