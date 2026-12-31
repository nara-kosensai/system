package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/outbox"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/accounts/internal/api"
	"github.com/fumikun/hr/services/accounts/internal/config"
	"github.com/fumikun/hr/services/accounts/internal/identity/adapter/in/web"
	idapp "github.com/fumikun/hr/services/accounts/internal/identity/app"
	iddomain "github.com/fumikun/hr/services/accounts/internal/identity/domain"
	idport "github.com/fumikun/hr/services/accounts/internal/identity/port"
	oidchttp "github.com/fumikun/hr/services/accounts/internal/oidc/adapter/in/http"
	oidcpg "github.com/fumikun/hr/services/accounts/internal/oidc/adapter/out/pg"
	oidcapp "github.com/fumikun/hr/services/accounts/internal/oidc/app"
	oidcdomain "github.com/fumikun/hr/services/accounts/internal/oidc/domain"
	oidcport "github.com/fumikun/hr/services/accounts/internal/oidc/port"
)

// oidcKeyHour は署名鍵の更新を見る時刻（日本時間の午前4時。06-FR-53）。
const oidcKeyHour = 4

// ProvideOIDC は OpenID Connect の Provider のサービスを作る。署名鍵の封じ鍵（ENC_KEYS_OIDC）がなければ、入口は 503 になる。
// 二者承認の操作（クライアントの登録・変更・削除と、鍵の緊急の更新）は identity の二者承認に登録する（06-FR-50・54）。
func ProvideOIDC(r *tx.PgxRunner, rec auditport.Recorder, kr *crypto.Keyring, cfg *config.Config, c clock.Clock,
	ident *idapp.Service, log *slog.Logger) *oidcapp.Service {
	s := &oidcapp.Service{
		Store: oidcpg.NewStore(r), Runner: r, Audit: rec,
		Dual:      oidcDual{Ident: ident},
		Sessions:  oidcSessions{Ident: ident},
		Ender:     oidcEnder{Ident: ident},
		Directory: oidcDirectory{R: r},
		Origin:    cfg.IDOrigin(),
		Now:       c.Now,
		Log:       log,
	}
	if kr != nil && kr.Has(crypto.PurposeOIDC) {
		s.Env = kr
	}
	registerOIDCDual(ident, s)
	return s
}

// ProvideOIDCHTTP は OpenID Connect の入口（Discovery・認可・トークン・UserInfo・JWKS）。
// 発行者は cfg.IDOrigin()。ログインや同意の画面への送り先は SPA の origin（AUTH_URL）。
func ProvideOIDCHTTP(svc *oidcapp.Service, cfg *config.Config, log *slog.Logger) (*oidchttp.Handler, error) {
	return oidchttp.New(svc, cfg.IDOrigin(), cfg.IDOrigin(), log)
}

// registerOIDCDual は、二者承認の承認のときに行う OIDC の操作を identity に登録する。
func registerOIDCDual(ident *idapp.Service, s *oidcapp.Service) {
	p := oidcDualPerformer{Svc: s}
	for _, a := range []string{oidcapp.ActionClientCreate, oidcapp.ActionClientUpdate, oidcapp.ActionClientDelete, oidcapp.ActionKeyEmergency} {
		ident.RegisterDual(a, p)
	}
}

// oidcDual は二者承認の申請を identity に作らせる（OIDC の口）。申請した人は、要求の人（ログイン中の管理者）。
type oidcDual struct{ Ident *idapp.Service }

var _ oidcport.Dual = oidcDual{}

func (d oidcDual) Request(ctx context.Context, _ oidcport.Caller, action, note string, data []byte) (oidcport.DualRequest, error) {
	pr := idport.PrincipalFrom(ctx)
	if pr == nil {
		return oidcport.DualRequest{}, iddomain.ErrNotAllowed
	}
	r, err := d.Ident.RequestAction(ctx, pr, action, note, json.RawMessage(data), idapp.Meta{RequestID: httpx.RequestID(ctx)})
	if err != nil {
		return oidcport.DualRequest{}, err
	}
	return oidcport.DualRequest{ID: r.ID, Action: r.Action, Status: r.Status, RequestedBy: r.RequestedBy, RequestedAt: r.RequestedAt}, nil
}

// oidcDualPerformer は承認された OIDC の操作を行う（identity の二者承認から呼ぶ）。
type oidcDualPerformer struct{ Svc *oidcapp.Service }

var _ idapp.DualPerformer = oidcDualPerformer{}

func (p oidcDualPerformer) Perform(ctx context.Context, approver *idport.Principal, d idapp.DualRequest, id uuid.UUID, m idapp.Meta) error {
	return p.Svc.ApplyDual(ctx, oidcCallerOf(approver, m), oidcapp.DualAction{ID: id, Action: d.Action, Data: d.Data, RequestedBy: d.RequestedBy})
}

// oidcCallerOf は承認した人を、OIDC の口の形にする。
func oidcCallerOf(p *idport.Principal, m idapp.Meta) oidcport.Caller {
	c := oidcport.Caller{RequestID: m.RequestID}
	if p != nil {
		c.PersonID, c.SessionID, c.AAL, c.AMR = p.PersonID, p.SessionID, p.AAL, p.AMR
	}
	return c
}

// oidcCaller は要求した人（ログイン中の主体）を、OIDC の口に渡す形にする。
func oidcCaller(ctx context.Context) oidcport.Caller {
	return oidcCallerOf(idport.PrincipalFrom(ctx), idapp.Meta{RequestID: httpx.RequestID(ctx)})
}

// oidcSessions は今のログイン（セッションと本人確認の時刻）を返す（identity の口）。ログインしていなければ nil。
type oidcSessions struct{ Ident *idapp.Service }

var _ oidcport.Sessions = oidcSessions{}

func (s oidcSessions) Current(ctx context.Context) (*oidcport.Login, error) {
	p := idport.PrincipalFrom(ctx)
	if p == nil {
		return nil, nil
	}
	at, err := s.Ident.SessionAuthTime(ctx, p.SessionID)
	if err != nil {
		return nil, err
	}
	return &oidcport.Login{PersonID: p.PersonID, SessionID: p.SessionID, AAL: p.AAL, AMR: p.AMR, AuthTime: at, SignupInvite: p.SignupInvite}, nil
}

// oidcEnder は RP 起点のログアウトで、人のセッションを終える（identity の口。終えたら identity が終了のイベントを出す）。
type oidcEnder struct{ Ident *idapp.Service }

var _ oidcport.SessionEnder = oidcEnder{}

func (e oidcEnder) EndSession(ctx context.Context, person, session uuid.UUID) error {
	return e.Ident.EndSessionByRP(ctx, person, session, idapp.Meta{RequestID: httpx.RequestID(ctx)})
}

// OIDCSessionsSubscriber は、人のセッションが終わったときに、トークンを失効させ、Back-Channel Logout を送る（06-FR-15・41）。
// 配信は outbox が再送する（送れなかったものは、あとでやり直す）。
type OIDCSessionsSubscriber struct{ Svc *oidcapp.Service }

var _ outbox.Subscriber = OIDCSessionsSubscriber{}

// Name は配信済みの記録のキー。変えない。
func (OIDCSessionsSubscriber) Name() string { return "oidc.backchannel-logout" }

// Topic は購読するトピック（identity の終了のイベント）。
func (OIDCSessionsSubscriber) Topic() string { return idapp.TopicSessionsEnded }

// Handle はイベントを処理する。壊れたイベントは捨てる。
func (s OIDCSessionsSubscriber) Handle(ctx context.Context, ev outbox.Event) error {
	var p oidcapp.SessionsEnded
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return nil
	}
	return s.Svc.HandleSessionsEnded(ctx, p)
}

// oidcDirectory は RP に出してよい人の情報を読む（人の表は identity の持ち物だが、読むだけの問い合わせをここでする）。
type oidcDirectory struct {
	R *tx.PgxRunner
}

var _ oidcport.Directory = oidcDirectory{}

// Person は人の情報。いなければ oidcapp.ErrNotFound。Kosensai ID が持つのはメール・表示名・状態・管理者の印だけ（06-FR-21）。
func (d oidcDirectory) Person(ctx context.Context, id uuid.UUID) (oidcport.Person, error) {
	var (
		p      oidcport.Person
		status string
	)
	err := d.R.Querier(ctx).QueryRow(ctx, `SELECT id, email, display_name, is_admin, status FROM account WHERE id = $1`, id).
		Scan(&p.ID, &p.Email, &p.DisplayName, &p.IsAdmin, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return oidcport.Person{}, oidcapp.ErrNotFound
	}
	if err != nil {
		return oidcport.Person{}, err
	}
	p.Active = status == "active"
	rows, err := d.R.Querier(ctx).Query(ctx, `SELECT DISTINCT provider FROM federated_identity WHERE person_id = $1 ORDER BY provider`, id)
	if err != nil {
		return oidcport.Person{}, err
	}
	defer rows.Close()
	p.Federations = []string{}
	for rows.Next() {
		var prov string
		if err := rows.Scan(&prov); err != nil {
			return oidcport.Person{}, err
		}
		p.Federations = append(p.Federations, prov)
	}
	return p, rows.Err()
}

// oidcKeyWorker は署名鍵の状態を進める（06-FR-53）。起動のときに一度（鍵がなければ作る）、その後は毎朝。
func oidcKeyWorker(svc *oidcapp.Service, log *slog.Logger, c clock.Clock) func(context.Context) {
	return func(ctx context.Context) {
		for {
			if svc.Ready() {
				if _, err := svc.RotateKeys(ctx); err != nil && ctx.Err() == nil {
					log.ErrorContext(ctx, "oidc: signing key rotation", "err", err)
				}
			}
			now := c.Now().In(jst)
			next := time.Date(now.Year(), now.Month(), now.Day(), oidcKeyHour, 0, 0, 0, jst)
			if !next.After(now) {
				next = next.AddDate(0, 0, 1)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(next.Sub(now)):
			}
		}
	}
}

// OIDCHandler は OpenID Connect の管理の API（クライアントと署名鍵。SPEC-06 §6・§7）。
// 認可・トークンなどの入口は ProvideOIDCHTTP の Handler が受ける（API の外）。
type OIDCHandler struct {
	Svc *oidcapp.Service
}

// oidcProblem は OIDC のエラーを、問題の応答に書く。書いたら true（呼び出し側は nil, nil を返す）。
func oidcWritten(ctx context.Context, err error) bool {
	w, r := web.HTTPFrom(ctx)
	switch {
	case errors.Is(err, oidcapp.ErrNotFound):
		httpx.WriteProblem(w, r, http.StatusNotFound, "not-found", "not found", "")
	case errors.Is(err, oidcapp.ErrConflict):
		httpx.WriteProblem(w, r, http.StatusConflict, "conflict", "the request conflicts with the current state", "")
	case errors.Is(err, oidcapp.ErrNotAllowed):
		httpx.WriteProblem(w, r, http.StatusForbidden, "not-allowed", "this operation is not allowed", "")
	case errors.Is(err, oidcdomain.ErrInvalidClient), errors.Is(err, oidcapp.ErrBadRequest):
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid-request", "the submitted content is invalid", "")
	case errors.Is(err, oidcapp.ErrUnavailable):
		httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "oidc-unavailable", "OpenID Connect is not available", "")
	default:
		return false
	}
	return true
}

func oidcClientDTO(c oidcapp.Client) api.OidcClient {
	out := api.OidcClient{Id: c.ID, Name: c.Name, Kind: api.OidcClientKind(c.Kind), FirstParty: c.FirstParty,
		RedirectUris: c.RedirectURIs, PostLogoutRedirectUris: c.PostLogoutRedirectURIs, AllowedScopes: c.AllowedScopes,
		SubjectType: api.OidcClientSubjectType(c.SubjectType), AuthMethod: api.OidcClientAuthMethod(c.AuthMethod),
		HasSecret: c.HasSecret, FedcmOrigins: c.FedCMOrigins, AccessTokenTtlSeconds: int64(c.AccessTokenTTL / time.Second),
		Disabled: c.Disabled(), CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
	if c.LogoURL != "" {
		v := c.LogoURL
		out.LogoUrl = &v
	}
	if c.BackchannelLogoutURI != "" {
		v := c.BackchannelLogoutURI
		out.BackchannelLogoutUri = &v
	}
	requirePAR := c.RequirePAR
	out.RequirePar = &requirePAR
	isService := c.Service
	out.Service = &isService
	if len(c.AllowedResources) > 0 {
		res := c.AllowedResources
		out.AllowedResources = &res
	}
	if len(c.JWKS) > 0 {
		var m map[string]any
		if json.Unmarshal(c.JWKS, &m) == nil {
			out.Jwks = &m
		}
	}
	return out
}

func oidcInput(b *api.OidcClientInput) oidcapp.ClientInput {
	in := oidcapp.ClientInput{Name: b.Name, Kind: string(b.Kind), RedirectURIs: b.RedirectUris,
		AllowedScopes: b.AllowedScopes, AccessTokenTTL: time.Duration(b.AccessTokenTtlSeconds) * time.Second}
	if b.Id != nil {
		in.ID = *b.Id
	}
	if b.LogoUrl != nil {
		in.LogoURL = *b.LogoUrl
	}
	if b.BackchannelLogoutUri != nil {
		in.BackchannelLogoutURI = *b.BackchannelLogoutUri
	}
	if b.FirstParty != nil {
		in.FirstParty = *b.FirstParty
	}
	if b.Service != nil {
		in.Service = *b.Service
	}
	if b.Disabled != nil {
		in.Disabled = *b.Disabled
	}
	if b.PostLogoutRedirectUris != nil {
		in.PostLogoutRedirectURIs = *b.PostLogoutRedirectUris
	}
	if b.FedcmOrigins != nil {
		in.FedCMOrigins = *b.FedcmOrigins
	}
	if b.AuthMethod != nil {
		in.AuthMethod = string(*b.AuthMethod)
	}
	if b.AllowedResources != nil {
		in.AllowedResources = *b.AllowedResources
	}
	if b.Jwks != nil {
		// 形は JSON のまま渡す（公開鍵かどうかは app が確かめる）
		if raw, err := json.Marshal(*b.Jwks); err == nil {
			in.JWKS = raw
		}
	}
	return in
}

func oidcNote(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func oidcDualDTO(d oidcport.DualRequest) api.DualRequest {
	return api.DualRequest{Id: d.ID, Action: api.DualRequestAction(d.Action), Status: api.DualRequestStatus(d.Status),
		RequestedBy: d.RequestedBy, RequestedAt: d.RequestedAt}
}

func oidcKeyDTO(k oidcapp.KeyView) api.OidcSigningKey {
	return api.OidcSigningKey{Kid: k.KID, State: api.OidcSigningKeyState(k.State), CreatedAt: k.CreatedAt,
		ActivatedAt: k.ActivatedAt, RetiredAt: k.RetiredAt}
}

// ListOidcClients はクライアントの一覧（秘密は含まない）。
func (h *OIDCHandler) ListOidcClients(ctx context.Context, _ api.ListOidcClientsRequestObject) (api.ListOidcClientsResponseObject, error) {
	list, err := h.Svc.ListClients(ctx)
	if err != nil {
		return nil, err
	}
	out := make(api.ListOidcClients200JSONResponse, 0, len(list))
	for _, c := range list {
		out = append(out, oidcClientDTO(c))
	}
	return out, nil
}

// GetOidcClient はクライアントを1件見る。
func (h *OIDCHandler) GetOidcClient(ctx context.Context, req api.GetOidcClientRequestObject) (api.GetOidcClientResponseObject, error) {
	c, err := h.Svc.GetClient(ctx, req.Id)
	if err != nil {
		if oidcWritten(ctx, err) {
			return nil, nil
		}
		return nil, err
	}
	return api.GetOidcClient200JSONResponse(oidcClientDTO(c)), nil
}

// CreateOidcClient はクライアントの登録を申請する（二者承認。06-FR-50）。
func (h *OIDCHandler) CreateOidcClient(ctx context.Context, req api.CreateOidcClientRequestObject) (api.CreateOidcClientResponseObject, error) {
	if req.Body == nil {
		return nil, oidcapp.ErrBadRequest
	}
	dr, err := h.Svc.RequestCreateClient(ctx, oidcCaller(ctx), oidcInput(req.Body), oidcNote(req.Body.Note))
	if err != nil {
		if oidcWritten(ctx, err) {
			return nil, nil
		}
		return nil, err
	}
	return api.CreateOidcClient201JSONResponse(oidcDualDTO(dr)), nil
}

// UpdateOidcClient はクライアントの変更を申請する（二者承認。無効化を含む）。
func (h *OIDCHandler) UpdateOidcClient(ctx context.Context, req api.UpdateOidcClientRequestObject) (api.UpdateOidcClientResponseObject, error) {
	if req.Body == nil {
		return nil, oidcapp.ErrBadRequest
	}
	dr, err := h.Svc.RequestUpdateClient(ctx, oidcCaller(ctx), req.Id, oidcInput(req.Body), oidcNote(req.Body.Note))
	if err != nil {
		if oidcWritten(ctx, err) {
			return nil, nil
		}
		return nil, err
	}
	return api.UpdateOidcClient201JSONResponse(oidcDualDTO(dr)), nil
}

// DeleteOidcClient はクライアントの削除を申請する（二者承認）。
func (h *OIDCHandler) DeleteOidcClient(ctx context.Context, req api.DeleteOidcClientRequestObject) (api.DeleteOidcClientResponseObject, error) {
	dr, err := h.Svc.RequestDeleteClient(ctx, oidcCaller(ctx), req.Id, "")
	if err != nil {
		if oidcWritten(ctx, err) {
			return nil, nil
		}
		return nil, err
	}
	return api.DeleteOidcClient202JSONResponse(oidcDualDTO(dr)), nil
}

// GetOidcClientSecret は承認された登録の秘密を、申請した人が一度だけ取り出す（06-FR-52）。
func (h *OIDCHandler) GetOidcClientSecret(ctx context.Context, req api.GetOidcClientSecretRequestObject) (api.GetOidcClientSecretResponseObject, error) {
	id, secret, err := h.Svc.TakeClientSecret(ctx, oidcCaller(ctx), req.DualId)
	if err != nil {
		if oidcWritten(ctx, err) {
			return nil, nil
		}
		return nil, err
	}
	return api.GetOidcClientSecret200JSONResponse{ClientId: id, ClientSecret: secret}, nil
}

// ListOidcKeys は署名鍵の一覧（秘密鍵は含まない）。
func (h *OIDCHandler) ListOidcKeys(ctx context.Context, _ api.ListOidcKeysRequestObject) (api.ListOidcKeysResponseObject, error) {
	list, err := h.Svc.ListKeys(ctx)
	if err != nil {
		return nil, err
	}
	out := make(api.ListOidcKeys200JSONResponse, 0, len(list))
	for _, k := range list {
		out = append(out, oidcKeyDTO(k))
	}
	return out, nil
}

// RequestOidcEmergencyRotation は署名鍵の緊急の更新を申請する（二者承認。06-FR-54）。
func (h *OIDCHandler) RequestOidcEmergencyRotation(ctx context.Context, req api.RequestOidcEmergencyRotationRequestObject) (api.RequestOidcEmergencyRotationResponseObject, error) {
	if req.Body == nil {
		return nil, oidcapp.ErrBadRequest
	}
	dr, err := h.Svc.RequestEmergencyRotation(ctx, oidcCaller(ctx), req.Body.Note)
	if err != nil {
		if oidcWritten(ctx, err) {
			return nil, nil
		}
		return nil, err
	}
	return api.RequestOidcEmergencyRotation201JSONResponse(oidcDualDTO(dr)), nil
}

// GetOidcConsentRequest は同意の画面に出す内容（SPEC-06 06-FR-30）。同意を待っていなければ 409。
func (h *OIDCHandler) GetOidcConsentRequest(ctx context.Context, req api.GetOidcConsentRequestRequestObject) (api.GetOidcConsentRequestResponseObject, error) {
	login, err := h.Svc.Sessions.Current(ctx)
	if err != nil {
		return nil, err
	}
	if login == nil {
		return nil, oidcapp.ErrNotAllowed
	}
	pc, err := h.Svc.PendingConsentFor(ctx, req.Params.Id, login)
	if err != nil {
		if oidcWritten(ctx, err) {
			return nil, nil
		}
		return nil, err
	}
	// 公式の印は、管理者の登録（二者承認）の first_party だけで決める。アプリが送る値は見ない
	cl := api.OidcConsentClient{Id: pc.Client.ID, Name: pc.Client.Name, Official: pc.Client.FirstParty}
	if pc.Client.LogoURL != "" {
		v := pc.Client.LogoURL
		cl.LogoUrl = &v
	}
	return api.GetOidcConsentRequest200JSONResponse{RequestId: pc.RequestID, Client: cl, Scopes: pc.Scopes}, nil
}

// AnswerOidcConsent は同意の答え（許す・拒む）。認可の結果の URL を返す（06-FR-30・31）。
func (h *OIDCHandler) AnswerOidcConsent(ctx context.Context, req api.AnswerOidcConsentRequestObject) (api.AnswerOidcConsentResponseObject, error) {
	if req.Body == nil {
		return nil, oidcapp.ErrBadRequest
	}
	login, err := h.Svc.Sessions.Current(ctx)
	if err != nil {
		return nil, err
	}
	if login == nil {
		return nil, oidcapp.ErrNotAllowed
	}
	u, err := h.Svc.FinishConsent(ctx, req.Body.RequestId, login, req.Body.Allow)
	if err != nil {
		if oidcWritten(ctx, err) {
			return nil, nil
		}
		return nil, err
	}
	return api.AnswerOidcConsent200JSONResponse{RedirectUrl: u}, nil
}

// ListMyOidcConsents は、自分が連携しているアプリの一覧（06-FR-31）。
func (h *OIDCHandler) ListMyOidcConsents(ctx context.Context, _ api.ListMyOidcConsentsRequestObject) (api.ListMyOidcConsentsResponseObject, error) {
	list, err := h.Svc.ListConsents(ctx, oidcCaller(ctx).PersonID)
	if err != nil {
		return nil, err
	}
	out := make(api.ListMyOidcConsents200JSONResponse, 0, len(list))
	for _, c := range list {
		o := api.OidcConsent{ClientId: c.ClientID, Name: c.Name, Scopes: c.Scopes, GrantedAt: c.GrantedAt}
		if c.LogoURL != "" {
			v := c.LogoURL
			o.LogoUrl = &v
		}
		out = append(out, o)
	}
	return out, nil
}

// RevokeMyOidcConsent は連携を取り消す。そのアプリのリフレッシュトークンとアクセストークンも失効させる（06-FR-31）。
func (h *OIDCHandler) RevokeMyOidcConsent(ctx context.Context, req api.RevokeMyOidcConsentRequestObject) (api.RevokeMyOidcConsentResponseObject, error) {
	if err := h.Svc.RevokeConsent(ctx, oidcCaller(ctx), req.ClientId); err != nil {
		if oidcWritten(ctx, err) {
			return nil, nil
		}
		return nil, err
	}
	return api.RevokeMyOidcConsent204Response{}, nil
}
