package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/google/wire"
	openapi_types "github.com/oapi-codegen/runtime/types"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/tx"
	authapp "github.com/fumikun/hr/libs/go/rp/auth/app"
	"github.com/fumikun/hr/libs/go/rp/web"
	"github.com/fumikun/hr/services/system/internal/api"
	dirapp "github.com/fumikun/hr/services/system/internal/directory/app"
	dirdomain "github.com/fumikun/hr/services/system/internal/directory/domain"
	"github.com/fumikun/hr/services/system/internal/identity/port"
	"github.com/fumikun/hr/services/system/internal/invite/adapter/out/pg"
	inviteapp "github.com/fumikun/hr/services/system/internal/invite/app"
	"github.com/fumikun/hr/services/system/internal/invite/domain"
	lgapp "github.com/fumikun/hr/services/system/internal/licensegroup/app"
)

// InviteSet は招待のリンクの Provider。
var InviteSet = wire.NewSet(ProvideInviteService, wire.Struct(new(InviteHandler), "*"))

// InviteHandler は招待のリンク（管理者と代表者の画面・公開の登録の画面）の口。
type InviteHandler struct {
	Svc *inviteapp.Service
	Cfg *config.Config
}

// ProvideInviteService は招待のリンクの組み立て。参加の所属は directory が作り、代表者かどうかも directory が決める。
// 登録チケットは KOS の RP（auth の OP）の鍵で作る。Kosensai ID はそのクライアントの鍵で検査する。
// Microsoft Entra ID に直接つなぐときは、登録チケットを作らない（Entra の要求には入れない。招待の id は pre-login の状態にある）。
func ProvideInviteService(r *tx.PgxRunner, c clock.Clock, ids idgen.Generator, rec auditport.Recorder, log *slog.Logger,
	cfg *config.Config, dir *dirapp.Service, op *authapp.OP, lic *lgapp.Service, env crypto.Envelope) *inviteapp.Service {
	var tickets inviteapp.Tickets = opTickets{O: op}
	if cfg.EntraEnabled() {
		tickets = entraTickets{}
	}
	return &inviteapp.Service{
		Store: pg.NewStore(r), Memberships: dir, Inviters: dir, Tickets: tickets, Licenses: lic,
		Runner: r, Clock: c, IDs: ids, Env: env, Audit: rec, Log: log,
	}
}

// opTickets は登録チケットを、KOS の RP の鍵で作る（auth の OP）。
type opTickets struct{ O *authapp.OP }

func (t opTickets) SignupTicket(invite string, now time.Time) (string, error) {
	return t.O.SignupTicket(invite, now)
}

// entraTickets は、Entra に直接つなぐときの登録チケット（作らない。空の値を返す）。
type entraTickets struct{}

func (entraTickets) SignupTicket(string, time.Time) (string, error) { return "", nil }

// signupStarter は、招待のリンクから登録を始める口（auth の入口）。使えないリンクは auth の ErrSignupUnusable にする。
type signupStarter struct{ S *inviteapp.Service }

func (s signupStarter) StartSignup(ctx context.Context, code string) (string, string, error) {
	id, ticket, err := s.S.StartSignup(ctx, code)
	if errors.Is(err, domain.ErrUnusable) {
		return "", "", authapp.ErrSignupUnusable
	}
	return id, ticket, err
}

// signupJoiner は、登録のログインの人を、招待の属性で KOS の人にする（auth の Joiner）。
type signupJoiner struct{ S *inviteapp.Service }

func (j signupJoiner) Join(ctx context.Context, invite string, person uuid.UUID, email, name string, m port.Meta) (bool, error) {
	created, err := j.S.Join(ctx, invite, person, email, name, m)
	var rv *dirdomain.RuleViolation
	if errors.As(err, &rv) {
		return false, &authapp.JoinRuleError{Rule: rv.Rule}
	}
	if errors.Is(err, domain.ErrUnusable) || errors.Is(err, domain.ErrEmailTaken) || errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrInvalid) {
		return false, authapp.ErrSignupUnusable
	}
	return created, err
}

// Register は、招待なしで初めてログインした学校の人を登録する（auth の Registrar）。
func (j signupJoiner) Register(ctx context.Context, person uuid.UUID, email, name string, m port.Meta) error {
	err := j.S.Register(ctx, person, email, name, m)
	if errors.Is(err, domain.ErrEmailTaken) || errors.Is(err, domain.ErrInvalid) {
		return authapp.ErrSignupUnusable
	}
	return err
}

// RedeemInviteCode は、ログイン中の人が招待コードを使い、コードの所属を付ける（10-FR-77）。
func (h *InviteHandler) RedeemInviteCode(ctx context.Context, req api.RedeemInviteCodeRequestObject) (api.RedeemInviteCodeResponseObject, error) {
	if err := h.Svc.Redeem(ctx, port.PrincipalFrom(ctx), req.Body.Code, h.meta(ctx)); err != nil {
		return nil, err
	}
	return api.RedeemInviteCode204Response{}, nil
}

func (h *InviteHandler) meta(ctx context.Context) port.Meta {
	_, r := web.HTTPFrom(ctx)
	return port.Meta{IP: web.ClientIP(r, h.Cfg.TrustProxy), UserAgent: r.UserAgent(), RequestID: httpx.RequestID(ctx)}
}

func toInviteLink(v inviteapp.View, now time.Time) api.InviteLink {
	l := api.InviteLink{
		Id: v.ID, Affiliation: api.InviteLinkAffiliation(v.Affiliation), CreatedAt: v.CreatedAt, ExpiresAt: v.ExpiresAt,
		Status: api.InviteLinkStatus(v.Status(now)), MaxUses: v.MaxUses, Uses: v.Uses, RevokedAt: v.RevokedAt,
		Users: []struct {
			DisplayName string             `json:"displayName"`
			PersonId    openapi_types.UUID `json:"personId"`
			UsedAt      time.Time          `json:"usedAt"`
		}{},
	}
	if v.Label != "" {
		l.Label = &v.Label
	}
	if v.Code != "" {
		l.Code = &v.Code
	}
	if v.ParticipationID != nil {
		pid := openapi_types.UUID(*v.ParticipationID)
		l.ParticipationId = &pid
		l.ParticipationName = &v.ParticipationName
		l.OrganizationName = &v.OrganizationName
	}
	if v.Role != "" {
		r := api.InviteLinkRole(v.Role)
		l.Role = &r
	}
	if v.LicenseGroup != "" {
		g := api.InviteLinkLicenseGroup(v.LicenseGroup)
		l.LicenseGroup = &g
		t := v.LicenseTitle
		l.LicenseTitle = &t
	}
	for _, u := range v.Users {
		l.Users = append(l.Users, struct {
			DisplayName string             `json:"displayName"`
			PersonId    openapi_types.UUID `json:"personId"`
			UsedAt      time.Time          `json:"usedAt"`
		}{DisplayName: u.DisplayName, PersonId: u.PersonID, UsedAt: u.UsedAt})
	}
	return l
}

// createdFrom は作った招待コード（平文つき）。形は一覧の項目と同じで、code を足す。
func createdFrom(l api.InviteLink, code string) api.CreatedInviteLink {
	c := api.CreatedInviteLink{
		Affiliation: api.CreatedInviteLinkAffiliation(l.Affiliation), CreatedAt: l.CreatedAt, ExpiresAt: l.ExpiresAt,
		Id: l.Id, Label: l.Label, MaxUses: l.MaxUses, OrganizationName: l.OrganizationName,
		ParticipationId: l.ParticipationId, ParticipationName: l.ParticipationName, RevokedAt: l.RevokedAt,
		Status: api.CreatedInviteLinkStatus(l.Status), Code: code, Users: l.Users,
	}
	if l.Role != nil {
		r := api.CreatedInviteLinkRole(*l.Role)
		c.Role = &r
	}
	if l.LicenseGroup != nil {
		g := api.CreatedInviteLinkLicenseGroup(*l.LicenseGroup)
		c.LicenseGroup = &g
		c.LicenseTitle = l.LicenseTitle
	}
	return c
}

// ListInviteTargets は、リンクを作れる参加の一覧（作るときの選択肢）。
func (h *InviteHandler) ListInviteTargets(ctx context.Context, _ api.ListInviteTargetsRequestObject) (api.ListInviteTargetsResponseObject, error) {
	list, err := h.Svc.Targets(ctx, port.PrincipalFrom(ctx))
	if err != nil {
		return nil, err
	}
	out := make(api.ListInviteTargets200JSONResponse, 0, len(list))
	for _, t := range list {
		out = append(out, api.InviteTarget{
			ParticipationId: openapi_types.UUID(t.ParticipationID), ParticipationName: t.ParticipationName, OrganizationName: t.OrganizationName,
			Kind: api.InviteTargetKind(t.Kind),
		})
	}
	return out, nil
}

// ListInviteLinks は招待のリンクの一覧（管理者は全部。代表者は自分の参加だけ）。
func (h *InviteHandler) ListInviteLinks(ctx context.Context, _ api.ListInviteLinksRequestObject) (api.ListInviteLinksResponseObject, error) {
	list, err := h.Svc.List(ctx, port.PrincipalFrom(ctx))
	if err != nil {
		return nil, err
	}
	now := h.Svc.Clock.Now()
	out := make(api.ListInviteLinks200JSONResponse, 0, len(list))
	for _, v := range list {
		out = append(out, toInviteLink(v, now))
	}
	return out, nil
}

// CreateInviteLink は招待コードを作る。
func (h *InviteHandler) CreateInviteLink(ctx context.Context, req api.CreateInviteLinkRequestObject) (api.CreateInviteLinkResponseObject, error) {
	in := domain.NewLink{
		Affiliation: string(req.Body.Affiliation), ExpiresAt: req.Body.ExpiresAt, MaxUses: req.Body.MaxUses,
	}
	if req.Body.Label != nil {
		in.Label = *req.Body.Label
	}
	if req.Body.ParticipationId != nil {
		p := uuid.UUID(*req.Body.ParticipationId).String()
		in.ParticipationID = &p
	}
	if req.Body.Role != nil {
		in.Role = string(*req.Body.Role)
	}
	if req.Body.LicenseGroup != nil {
		in.LicenseGroup = string(*req.Body.LicenseGroup)
	}
	if req.Body.LicenseTitle != nil {
		in.LicenseTitle = *req.Body.LicenseTitle
	}
	c, err := h.Svc.Create(ctx, port.PrincipalFrom(ctx), in, h.meta(ctx))
	if err != nil {
		return nil, err
	}
	return api.CreateInviteLink201JSONResponse(createdFrom(toInviteLink(c, h.Svc.Clock.Now()), c.Code)), nil
}

// RevokeInviteLink は招待のリンクを取り消す。
func (h *InviteHandler) RevokeInviteLink(ctx context.Context, req api.RevokeInviteLinkRequestObject) (api.RevokeInviteLinkResponseObject, error) {
	if err := h.Svc.Revoke(ctx, port.PrincipalFrom(ctx), uuid.UUID(req.Id), h.meta(ctx)); err != nil {
		return nil, err
	}
	return api.RevokeInviteLink204Response{}, nil
}

// ViewJoinLink は、登録の画面に出す内容（公開）。使えないリンクは 410。
func (h *InviteHandler) ViewJoinLink(ctx context.Context, req api.ViewJoinLinkRequestObject) (api.ViewJoinLinkResponseObject, error) {
	v, err := h.Svc.Lookup(ctx, req.Code)
	if err != nil {
		return nil, err
	}
	out := api.ViewJoinLink200JSONResponse{Affiliation: api.JoinLinkViewAffiliation(v.Affiliation), ExpiresAt: v.ExpiresAt}
	if v.ParticipationID != nil {
		out.ParticipationName = &v.ParticipationName
		out.OrganizationName = &v.OrganizationName
	}
	if v.Role != "" {
		r := api.JoinLinkViewRole(v.Role)
		out.Role = &r
	}
	return out, nil
}

// ListUnusedPeople は、招待コードを一度も使っていない人の一覧（管理者。10-FR-54）。
func (h *InviteHandler) ListUnusedPeople(ctx context.Context, _ api.ListUnusedPeopleRequestObject) (api.ListUnusedPeopleResponseObject, error) {
	list, err := h.Svc.ListUnused(ctx, port.PrincipalFrom(ctx))
	if err != nil {
		return nil, err
	}
	out := make(api.ListUnusedPeople200JSONResponse, 0, len(list))
	for _, p := range list {
		belongs := p.Belongs
		if belongs == nil {
			belongs = []string{}
		}
		out = append(out, api.UnusedPerson{PersonId: p.ID, DisplayName: p.DisplayName, Email: p.Email,
			Affiliation: api.UnusedPersonAffiliation(p.Affiliation), Belongs: belongs, SoleRepresentative: p.SoleRepresentative})
	}
	return out, nil
}

// DeleteUnusedPeople は、選んだ人のうち招待コードを一度も使っていない人を消す（管理者。10-FR-54）。消せない人は理由を返す。
func (h *InviteHandler) DeleteUnusedPeople(ctx context.Context, req api.DeleteUnusedPeopleRequestObject) (api.DeleteUnusedPeopleResponseObject, error) {
	if req.Body == nil {
		return nil, domain.ErrInvalid
	}
	n, skipped, err := h.Svc.DeleteUnused(ctx, port.PrincipalFrom(ctx), req.Body.PersonIds, h.meta(ctx))
	if err != nil {
		return nil, err
	}
	out := api.DeleteUnusedPeopleResult{Deleted: n, Skipped: []api.SkippedUnusedPerson{}}
	for _, s := range skipped {
		out.Skipped = append(out.Skipped, api.SkippedUnusedPerson{PersonId: s.ID, Reason: api.SkippedUnusedPersonReason(s.Reason)})
	}
	return api.DeleteUnusedPeople200JSONResponse(out), nil
}

// inviteProblem は招待のリンクのエラーを、HTTP の問題（RFC 9457）に写す。
// 使えないリンク（期限切れ・取り消し・上限・無い）は 410。画面はこの種類を見て、理由を日本語で出す。
func inviteProblem(err error) (status int, typ, title string, ok bool) {
	switch {
	case errors.Is(err, domain.ErrUnusable):
		return http.StatusGone, "invite-link-unusable", "the invite code is expired, revoked, used up, or does not exist", true
	case errors.Is(err, domain.ErrInvalid):
		return http.StatusBadRequest, "invalid-invite-link", "the invite code input does not meet the rules", true
	case errors.Is(err, domain.ErrNotAllowed):
		return http.StatusForbidden, "forbidden", "not allowed", true
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound, "not-found", "not found", true
	case errors.Is(err, domain.ErrEmailTaken):
		return http.StatusConflict, "email-taken", "the email is already used by another person", true
	}
	return 0, "", "", false
}
