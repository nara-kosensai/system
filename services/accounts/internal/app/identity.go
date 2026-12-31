package app

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	openapi_types "github.com/oapi-codegen/runtime/types"

	auditpg "github.com/fumikun/hr/libs/go/audit/adapter/out/pg"
	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/accounts/internal/api"
	"github.com/fumikun/hr/services/accounts/internal/config"
	"github.com/fumikun/hr/services/accounts/internal/identity/adapter/in/web"
	idapp "github.com/fumikun/hr/services/accounts/internal/identity/app"
	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
	"github.com/fumikun/hr/services/accounts/internal/identity/port"
)

func ProvideCookies(cfg *config.Config) web.Cookies { return web.Cookies{Secure: cfg.SecureCookies()} }

func ProvideAuditRecorder(r *tx.PgxRunner, c clock.Clock, ids idgen.Generator) auditport.Recorder {
	return auditpg.NewRecorder(r, c, ids)
}

// SessionMiddleware はログインの Cookie を読んで、主体を ctx に入れる
type SessionMiddleware func(http.Handler) http.Handler

func ProvideSessionMiddleware(cfg *config.Config, s *idapp.Service, c web.Cookies, log *slog.Logger) SessionMiddleware {
	return web.Middleware(s, c, log)
}

// IdentityHandler は ID 基盤の API（/api/v1/auth・/me・/admin/people）。
type IdentityHandler struct {
	Svc     *idapp.Service
	Cookies web.Cookies
	Cfg     *config.Config
}

func (h *IdentityHandler) meta(ctx context.Context) (idapp.Meta, http.ResponseWriter, *http.Request) {
	w, r := web.HTTPFrom(ctx)
	return idapp.Meta{IP: web.ClientIP(r, h.Cfg.TrustProxy), UserAgent: r.UserAgent(), RequestID: httpx.RequestID(ctx)}, w, r
}

// enabled は、この API が使えるか（Kosensai ID はいつも使える。KOS の移行の段の切り替えは持たない）
func (h *IdentityHandler) enabled() error { return nil }

func (h *IdentityHandler) me(ctx context.Context, p *port.Principal) (api.Me, error) {
	has, err := h.Svc.HasPasskey(ctx, p.PersonID)
	if err != nil {
		return api.Me{}, err
	}
	m := api.Me{
		Id: p.PersonID, Email: p.Email, Name: p.Name, IsAdmin: p.IsAdmin, Aal: api.MeAal(p.AAL), Amr: p.AMR,
		HasPasskey: has,
	}
	if m.Amr == nil {
		m.Amr = []string{}
	}
	return m, nil
}

func (h *IdentityHandler) login(ctx context.Context, l *idapp.Login) (api.Me, error) {
	w, _ := web.HTTPFrom(ctx)
	h.Cookies.SetSession(w, l.Token)
	return h.me(ctx, l.Principal)
}

func toMap(v any) (map[string]any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	return m, json.Unmarshal(b, &m)
}

func (h *IdentityHandler) PasskeyLoginOptions(ctx context.Context, _ api.PasskeyLoginOptionsRequestObject) (api.PasskeyLoginOptionsResponseObject, error) {
	if err := h.enabled(); err != nil {
		return nil, err
	}
	_, w, r := h.meta(ctx)
	o, err := h.Svc.BeginPasskeyLogin(ctx, h.Cookies.Pre(w, r))
	if err != nil {
		return nil, err
	}
	m, err := toMap(o)
	return api.PasskeyLoginOptions200JSONResponse{WebAuthnOptionsJSONResponse: m}, err
}

func (h *IdentityHandler) PasskeyLoginVerify(ctx context.Context, req api.PasskeyLoginVerifyRequestObject) (api.PasskeyLoginVerifyResponseObject, error) {
	if err := h.enabled(); err != nil {
		return nil, err
	}
	m, _, r := h.meta(ctx)
	body, _ := json.Marshal(req.Body)
	l, err := h.Svc.FinishPasskeyLogin(ctx, h.Cookies.ExistingPre(r), body, m)
	if err != nil {
		return nil, err
	}
	me, err := h.login(ctx, l)
	return api.PasskeyLoginVerify200JSONResponse{MeJSONResponse: api.MeJSONResponse(me)}, err
}

func redirect(to string) api.RedirectResponse {
	return api.RedirectResponse{Headers: api.RedirectResponseHeaders{Location: &to}}
}

func (h *IdentityHandler) MicrosoftStart(ctx context.Context, req api.MicrosoftStartRequestObject) (api.MicrosoftStartResponseObject, error) {
	response, err := h.startProvider(ctx, "microsoft", stringValue(req.Params.Purpose, "login"), req.Params.ReturnTo)
	if err != nil {
		return nil, err
	}
	return api.MicrosoftStart302Response(response), nil
}

func (h *IdentityHandler) MicrosoftCallback(ctx context.Context, req api.MicrosoftCallbackRequestObject) (api.MicrosoftCallbackResponseObject, error) {
	response, err := h.providerCallback(ctx, "microsoft", req.Params.Error, req.Params.Code, req.Params.State)
	if err != nil {
		return nil, err
	}
	return api.MicrosoftCallback302Response(response), nil
}

func (h *IdentityHandler) GoogleStart(ctx context.Context, req api.GoogleStartRequestObject) (api.GoogleStartResponseObject, error) {
	response, err := h.startProvider(ctx, "google", stringValue(req.Params.Purpose, "login"), req.Params.ReturnTo)
	if err != nil {
		return nil, err
	}
	return api.GoogleStart302Response(response), nil
}

func (h *IdentityHandler) GoogleCallback(ctx context.Context, req api.GoogleCallbackRequestObject) (api.GoogleCallbackResponseObject, error) {
	response, err := h.providerCallback(ctx, "google", req.Params.Error, req.Params.Code, req.Params.State)
	if err != nil {
		return nil, err
	}
	return api.GoogleCallback302Response(response), nil
}

func (h *IdentityHandler) GithubStart(ctx context.Context, req api.GithubStartRequestObject) (api.GithubStartResponseObject, error) {
	response, err := h.startProvider(ctx, "github", stringValue(req.Params.Purpose, "login"), req.Params.ReturnTo)
	if err != nil {
		return nil, err
	}
	return api.GithubStart302Response(response), nil
}

func (h *IdentityHandler) GithubCallback(ctx context.Context, req api.GithubCallbackRequestObject) (api.GithubCallbackResponseObject, error) {
	response, err := h.providerCallback(ctx, "github", req.Params.Error, req.Params.Code, req.Params.State)
	if err != nil {
		return nil, err
	}
	return api.GithubCallback302Response(response), nil
}

func stringValue[T ~string](value *T, fallback string) string {
	if value == nil {
		return fallback
	}
	return string(*value)
}

func (h *IdentityHandler) startProvider(ctx context.Context, provider, purpose string, returnTo *string) (api.RedirectResponse, error) {
	if err := h.enabled(); err != nil {
		return api.RedirectResponse{}, err
	}
	_, w, r := h.meta(ctx)
	u, err := h.Svc.ProviderStart(ctx, provider, h.Cookies.Pre(w, r), purpose, port.PrincipalFrom(ctx), stringValue(returnTo, ""))
	if err != nil {
		return api.RedirectResponse{}, err
	}
	return redirect(u), nil
}

func (h *IdentityHandler) providerCallback(ctx context.Context, provider string, providerError, code, state *string) (api.RedirectResponse, error) {
	if err := h.enabled(); err != nil {
		return api.RedirectResponse{}, err
	}
	m, w, r := h.meta(ctx)
	fail := func(reason string) api.RedirectResponse { return redirect("/login?error=" + reason) }
	if providerError != nil || code == nil || state == nil {
		return fail("login_failed"), nil
	}
	res, err := h.Svc.ProviderCallback(ctx, provider, h.Cookies.ExistingPre(r), *state, *code, m)
	if err != nil {
		reason := ""
		switch {
		case errors.Is(err, domain.ErrMicrosoftFirst):
			reason = "microsoft_first"
		case errors.Is(err, domain.ErrLinkConflict):
			reason = "conflict"
		case errors.Is(err, domain.ErrEmailUnverified):
			reason = "email_unverified"
		case errors.Is(err, domain.ErrLoginFailed):
			reason = "login_failed"
		}
		if reason == "" {
			return api.RedirectResponse{}, err
		}
		// 連携の画面からの連携の失敗は、設定の画面へ戻す（ログインの画面ではない）
		if res != nil && res.Purpose == "link" {
			return redirect("/settings/security?error=" + reason), nil
		}
		return fail(reason), nil
	}
	if err != nil {
		return api.RedirectResponse{}, err
	}
	if res.Purpose == "link" {
		return redirect("/settings/security?linked=" + provider), nil
	}
	if res.Login.Pending {
		h.Cookies.SetPre(w, res.Login.Token)
		return redirect("/login/second-factor?next=" + url.QueryEscape(res.ReturnTo)), nil
	}
	h.Cookies.SetSession(w, res.Login.Token)
	return redirect(res.ReturnTo), nil
}

func (h *IdentityHandler) DevLogin(ctx context.Context, req api.DevLoginRequestObject) (api.DevLoginResponseObject, error) {
	if err := h.enabled(); err != nil {
		return nil, err
	}
	m, _, _ := h.meta(ctx)
	l, err := h.Svc.DevLoginAs(ctx, req.Body.Email, m)
	if err != nil {
		return nil, err
	}
	if h.pending(ctx, l) {
		return api.DevLogin202JSONResponse{SecondFactorRequired: api.True}, nil
	}
	me, err := h.login(ctx, l)
	return api.DevLogin200JSONResponse{MeJSONResponse: api.MeJSONResponse(me)}, err
}

// pending は、2つ目の要素を待つログインなら、その状態の Cookie を書いて true を返す（セッションは作らない）。
func (h *IdentityHandler) pending(ctx context.Context, l *idapp.Login) bool {
	if !l.Pending {
		return false
	}
	w, _ := web.HTTPFrom(ctx)
	h.Cookies.SetPre(w, l.Token)
	return true
}

// SecondFactorTotp は、2つ目の要素（認証アプリのコード）でログインを完了する（05-FR-10・11）。
func (h *IdentityHandler) SecondFactorTotp(ctx context.Context, req api.SecondFactorTotpRequestObject) (api.SecondFactorTotpResponseObject, error) {
	if err := h.enabled(); err != nil {
		return nil, err
	}
	me, err := h.secondFactor(ctx, domain.FactorTOTP, req.Body.Code)
	return api.SecondFactorTotp200JSONResponse{MeJSONResponse: api.MeJSONResponse(me)}, err
}

// SecondFactorRecoveryCode は、2つ目の要素（リカバリーコード）でログインを完了する（05-FR-08・11）。
func (h *IdentityHandler) SecondFactorRecoveryCode(ctx context.Context, req api.SecondFactorRecoveryCodeRequestObject) (api.SecondFactorRecoveryCodeResponseObject, error) {
	if err := h.enabled(); err != nil {
		return nil, err
	}
	me, err := h.secondFactor(ctx, domain.FactorRecoveryCode, req.Body.Code)
	return api.SecondFactorRecoveryCode200JSONResponse{MeJSONResponse: api.MeJSONResponse(me)}, err
}

// secondFactor は2つ目の要素を検査し、セッションを作る。待ち状態の Cookie は使ったら消す。
func (h *IdentityHandler) secondFactor(ctx context.Context, f domain.Factor, code string) (api.Me, error) {
	m, w, r := h.meta(ctx)
	l, err := h.Svc.FinishSecondFactor(ctx, h.Cookies.ExistingPre(r), f, code, m)
	if err != nil {
		return api.Me{}, err
	}
	h.Cookies.ClearPre(w)
	return h.login(ctx, l)
}

func (h *IdentityHandler) Logout(ctx context.Context, _ api.LogoutRequestObject) (api.LogoutResponseObject, error) {
	m, w, _ := h.meta(ctx)
	if err := h.Svc.Logout(ctx, port.PrincipalFrom(ctx), m); err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	h.Cookies.ClearSession(w)
	return api.Logout204Response{}, nil
}

func (h *IdentityHandler) StepUpPasskeyOptions(ctx context.Context, _ api.StepUpPasskeyOptionsRequestObject) (api.StepUpPasskeyOptionsResponseObject, error) {
	_, w, r := h.meta(ctx)
	o, err := h.Svc.BeginStepUp(ctx, port.PrincipalFrom(ctx), h.Cookies.Pre(w, r))
	if err != nil {
		return nil, err
	}
	m, err := toMap(o)
	return api.StepUpPasskeyOptions200JSONResponse{WebAuthnOptionsJSONResponse: m}, err
}

func (h *IdentityHandler) StepUpPasskeyVerify(ctx context.Context, req api.StepUpPasskeyVerifyRequestObject) (api.StepUpPasskeyVerifyResponseObject, error) {
	m, w, r := h.meta(ctx)
	p := port.PrincipalFrom(ctx)
	body, _ := json.Marshal(req.Body)
	tok, err := h.Svc.FinishStepUp(ctx, p, h.Cookies.ExistingPre(r), body, m)
	if err != nil {
		return nil, err
	}
	h.Cookies.SetSession(w, tok)
	np, err := h.Svc.Resolve(ctx, tok)
	if err != nil || np == nil {
		return nil, errors.Join(err, errors.New("step-up: cannot read the new session"))
	}
	me, err := h.me(ctx, np)
	return api.StepUpPasskeyVerify200JSONResponse{MeJSONResponse: api.MeJSONResponse(me)}, err
}

func (h *IdentityHandler) GetMe(ctx context.Context, _ api.GetMeRequestObject) (api.GetMeResponseObject, error) {
	me, err := h.me(ctx, port.PrincipalFrom(ctx))
	return api.GetMe200JSONResponse{MeJSONResponse: api.MeJSONResponse(me)}, err
}

func (h *IdentityHandler) ListMyFederations(ctx context.Context, _ api.ListMyFederationsRequestObject) (api.ListMyFederationsResponseObject, error) {
	list, err := h.Svc.Federations(ctx, port.PrincipalFrom(ctx))
	if err != nil {
		return nil, err
	}
	out := make(api.ListMyFederations200JSONResponse, 0, len(list))
	for _, federation := range list {
		out = append(out, api.Federation{
			Provider: api.FederationProvider(federation.Provider),
			LinkedAt: federation.LinkedAt,
		})
	}
	return out, nil
}

func (h *IdentityHandler) UnlinkMyFederation(ctx context.Context, req api.UnlinkMyFederationRequestObject) (api.UnlinkMyFederationResponseObject, error) {
	m, _, _ := h.meta(ctx)
	err := h.Svc.UnlinkProvider(ctx, port.PrincipalFrom(ctx), req.Provider, m)
	if errors.Is(err, domain.ErrLastMicrosoft) {
		return api.UnlinkMyFederation409Response{}, nil
	}
	if err != nil {
		return nil, err
	}
	return api.UnlinkMyFederation204Response{}, nil
}

func (h *IdentityHandler) ListMyPasskeys(ctx context.Context, _ api.ListMyPasskeysRequestObject) (api.ListMyPasskeysResponseObject, error) {
	ks, err := h.Svc.Passkeys(ctx, port.PrincipalFrom(ctx))
	if err != nil {
		return nil, err
	}
	out := api.ListMyPasskeys200JSONResponse{}
	for _, k := range ks {
		out = append(out, passkeyDTO(k))
	}
	return out, nil
}

func passkeyDTO(k idapp.Passkey) api.Passkey {
	return api.Passkey{Id: k.ID, Nickname: k.Nickname, BackupEligible: k.BackupEligible, Flagged: k.FlaggedAt != nil, CreatedAt: k.CreatedAt, LastUsedAt: k.LastUsedAt}
}

func (h *IdentityHandler) MyPasskeyOptions(ctx context.Context, _ api.MyPasskeyOptionsRequestObject) (api.MyPasskeyOptionsResponseObject, error) {
	_, w, r := h.meta(ctx)
	o, err := h.Svc.BeginPasskeyRegistration(ctx, port.PrincipalFrom(ctx), h.Cookies.Pre(w, r))
	if err != nil {
		return nil, err
	}
	m, err := toMap(o)
	return api.MyPasskeyOptions200JSONResponse{WebAuthnOptionsJSONResponse: m}, err
}

func (h *IdentityHandler) RegisterMyPasskey(ctx context.Context, req api.RegisterMyPasskeyRequestObject) (api.RegisterMyPasskeyResponseObject, error) {
	m, w, r := h.meta(ctx)
	body, _ := json.Marshal(req.Body.Credential)
	nick := ""
	if req.Body.Nickname != nil {
		nick = strings.TrimSpace(*req.Body.Nickname)
	}
	if nick == "" {
		nick = idapp.DeviceLabel(m.UserAgent)
	}
	p := port.PrincipalFrom(ctx)
	k, err := h.Svc.FinishPasskeyRegistration(ctx, p, h.Cookies.ExistingPre(r), body, nick, m)
	if err != nil {
		return nil, err
	}
	// 登録したパスキーは、今のログインの2つ目の要素になる（aal2 に上がる。作り直したトークンに入れ替える）
	tok, err := h.Svc.RaiseSession(ctx, p, domain.FactorPasskey, m)
	if err != nil {
		return nil, err
	}
	h.Cookies.SetSession(w, tok)
	return api.RegisterMyPasskey201JSONResponse(passkeyDTO(*k)), nil
}

func (h *IdentityHandler) RenameMyPasskey(ctx context.Context, req api.RenameMyPasskeyRequestObject) (api.RenameMyPasskeyResponseObject, error) {
	m, _, _ := h.meta(ctx)
	if err := h.Svc.RenamePasskey(ctx, port.PrincipalFrom(ctx), req.Id, strings.TrimSpace(req.Body.Nickname), m); err != nil {
		return nil, err
	}
	return api.RenameMyPasskey204Response{}, nil
}

func (h *IdentityHandler) DeleteMyPasskey(ctx context.Context, req api.DeleteMyPasskeyRequestObject) (api.DeleteMyPasskeyResponseObject, error) {
	m, _, _ := h.meta(ctx)
	if err := h.Svc.DeletePasskey(ctx, port.PrincipalFrom(ctx), req.Id, m); err != nil {
		return nil, err
	}
	return api.DeleteMyPasskey204Response{}, nil
}

func (h *IdentityHandler) ListMySessions(ctx context.Context, _ api.ListMySessionsRequestObject) (api.ListMySessionsResponseObject, error) {
	p := port.PrincipalFrom(ctx)
	ss, err := h.Svc.Sessions(ctx, p)
	if err != nil {
		return nil, err
	}
	out := api.ListMySessions200JSONResponse{}
	for _, s := range ss {
		out = append(out, api.SessionInfo{Id: s.ID, DeviceLabel: s.DeviceLabel, Aal: s.AAL, Current: s.ID == p.SessionID, CreatedAt: s.CreatedAt, LastSeenAt: s.LastSeenAt})
	}
	return out, nil
}

func (h *IdentityHandler) RevokeMySession(ctx context.Context, req api.RevokeMySessionRequestObject) (api.RevokeMySessionResponseObject, error) {
	m, _, _ := h.meta(ctx)
	if err := h.Svc.RevokeSession(ctx, port.PrincipalFrom(ctx), req.Id, m); err != nil {
		return nil, err
	}
	return api.RevokeMySession204Response{}, nil
}

// SuspendPerson は人を停止し、その人のセッションを全部失効させる（管理者。二者承認はしない）。
func (h *IdentityHandler) SuspendPerson(ctx context.Context, req api.SuspendPersonRequestObject) (api.SuspendPersonResponseObject, error) {
	m, _, _ := h.meta(ctx)
	if err := h.Svc.Suspend(ctx, port.PrincipalFrom(ctx), req.Id, m); err != nil {
		return nil, err
	}
	return api.SuspendPerson204Response{}, nil
}

func (h *IdentityHandler) ReactivatePerson(ctx context.Context, req api.ReactivatePersonRequestObject) (api.ReactivatePersonResponseObject, error) {
	m, _, _ := h.meta(ctx)
	if err := h.Svc.Reactivate(ctx, port.PrincipalFrom(ctx), req.Id, m); err != nil {
		return nil, err
	}
	return api.ReactivatePerson204Response{}, nil
}

func (h *IdentityHandler) RevokePersonSessions(ctx context.Context, req api.RevokePersonSessionsRequestObject) (api.RevokePersonSessionsResponseObject, error) {
	m, _, _ := h.meta(ctx)
	n, err := h.Svc.RevokeAll(ctx, port.PrincipalFrom(ctx), req.Id, m)
	if err != nil {
		return nil, err
	}
	return api.RevokePersonSessions200JSONResponse{Revoked: n}, nil
}

// RunDormancy は年度末の休眠を行う（管理者。KOS が送った「まだ使う」人の一覧（新しいものだけ）を除く。03-FR-72）。
func (h *IdentityHandler) RunDormancy(ctx context.Context, req api.RunDormancyRequestObject) (api.RunDormancyResponseObject, error) {
	m, _, _ := h.meta(ctx)
	res, err := h.Svc.Dormancy(ctx, port.PrincipalFrom(ctx), req.Body.Year, req.Body.DryRun, m)
	if err != nil {
		return nil, err
	}
	out := api.RunDormancy200JSONResponse{Count: res.Count, People: make([]api.DormancyPerson, 0, len(res.People))}
	for _, t := range res.People {
		out.People = append(out.People, api.DormancyPerson{PersonId: openapi_types.UUID(t.PersonID), DisplayName: t.DisplayName})
	}
	return out, nil
}
