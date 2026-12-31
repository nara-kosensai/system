// Package http は OpenID Connect の Provider の HTTP の入口（SPEC-06 §3）。
// 認可・トークン・UserInfo・JWKS は zitadel/oidc（op）の処理に任せ、認可要求の続き（ログイン後）と Discovery はここで作る。
package http

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/fumikun/hr/services/accounts/internal/oidc/app"
	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
)

// 公開の経路（SPEC-06 §3）。認可・PAR・トークン・UserInfo・JWKS と Discovery。
const (
	PathDiscovery  = "/.well-known/openid-configuration"
	PathAuthorize  = "/oauth2/authorize"
	PathPAR        = "/oauth2/par"
	PathContinue   = app.ContinuePath // セッションを読むため /api/v1 の下（app.ContinuePath）
	PathToken      = "/oauth2/token"
	PathUserinfo   = "/oauth2/userinfo"
	PathJWKS       = "/oauth2/jwks"
	PathEndSession = "/oauth2/end_session" // RP 起点のログアウト（06-FR-40）
	// ログインの画面（SPA）。next は同じ配信元の相対の経路（TODO: SPA の /login が next を読むこと）
	PathLogin = "/login"
	// 同意の画面（SPA）。id は認可要求の id（同意の JSON は /api/v1/oauth2/consent）
	PathConsent = "/consent"
	// ログアウトの後の画面（SPA）
	PathLoggedOut = "/logged-out"
)

// Handler は OpenID Connect の Provider の入口。
type Handler struct {
	Svc    *app.Service
	Issuer string // 発行者（IdP の公開の origin。ID_PUBLIC_ORIGIN）
	// spaOrigin は SPA（ログイン・同意・ログアウト後の画面）の origin（AUTH_URL）。IdP の origin とは分けて送る
	spaOrigin string
	Log       *slog.Logger
	provider  *op.Provider
}

// New は zitadel/oidc の Provider を組み立てる。issuer は https の発行者（開発では http の localhost も可）。
// spaOrigin は SPA の origin（空なら相対の送り先のまま）。
func New(svc *app.Service, issuer, spaOrigin string, log *slog.Logger) (*Handler, error) {
	// CryptoKey は不透明なトークンと一部の暗号の既定にだけ使う。この実装はそれを使わない（アクセストークンは JWT）ので、
	// 複数のレプリカで違っても困らない
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	cfg := &op.Config{
		CryptoKey:      [32]byte(key),
		CryptoKeyId:    "oidc-1",
		CodeMethodS256: true,
		AuthorizationResponseIssParameterSupported: true,
		SupportedScopes: domain.SupportedScopes,
		SupportedClaims: []string{"sub", "name", "email", "email_verified", "kosensai:roles", "sid", "auth_time", "amr", "acr"},
		// 機密は PAR を必須にする（クライアントごと）。public は PAR なしでも使える
		RequestObjectSupported: false,
	}
	storage := &app.Storage{S: svc}
	opts := []op.Option{
		op.WithCustomEndpoints(op.NewEndpoint(PathAuthorize), op.NewEndpoint(PathToken), op.NewEndpoint(PathUserinfo),
			op.NewEndpoint("/oauth2/revoke"), op.NewEndpoint("/oauth2/logout"), op.NewEndpoint(PathJWKS)),
	}
	if u, err := url.Parse(issuer); err == nil && u.Scheme == "http" {
		opts = append(opts, op.WithAllowInsecure())
	}
	p, err := op.NewProvider(cfg, storage, op.StaticIssuer(issuer), opts...)
	if err != nil {
		return nil, err
	}
	return &Handler{Svc: svc, Issuer: issuer, spaOrigin: spaOrigin, Log: log, provider: p}, nil
}

// Register は経路を mux に登録する（認可・PAR・トークン・UserInfo・JWKS・Discovery・続き・ログアウト）。
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+PathDiscovery, h.guard(h.discovery))
	mux.HandleFunc("GET "+PathAuthorize, h.guard(h.authorize))
	mux.HandleFunc("POST "+PathAuthorize, h.guard(h.authorize))
	mux.HandleFunc("POST "+PathPAR, h.guard(h.par))
	mux.HandleFunc("GET "+PathContinue, h.guard(h.continueAuth))
	mux.HandleFunc("POST "+PathToken, h.guard(h.token))
	mux.HandleFunc("GET "+PathEndSession, h.guard(h.endSession))
	mux.HandleFunc("POST "+PathEndSession, h.guard(h.endSession))
	mux.HandleFunc(PathUserinfo, h.guard(h.userinfo))
	mux.HandleFunc(PathJWKS, h.guard(h.provider.ServeHTTP))
}

// guard は署名鍵の封じ鍵（ENC_KEYS_OIDC）がなければ 503 を返す（SPEC-06 §9 の運用）。
func (h *Handler) guard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.Svc.Ready() {
			http.Error(w, "OpenID Connect is not available", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		next(w, r)
	}
}

// authorizer は op の認可の処理に、この module の検査（CheckAuthorize と PAR の必須）を差し込む。
type authorizer struct {
	*op.Provider
	svc    *app.Service
	pushed bool // PAR（request_uri）で来た
}

// ValidateAuthRequest は登録との照合・スコープの絞り・PAR の必須を行う（op の既定の検査の代わり）。
func (a authorizer) ValidateAuthRequest(ctx context.Context, req *oidc.AuthRequest, _ op.Storage, _ *op.IDTokenHintVerifier) (string, error) {
	if err := a.svc.CheckAuthorize(ctx, req); err != nil {
		return "", err
	}
	return "", a.svc.CheckPushed(ctx, req.ClientID, a.pushed)
}

// authorize は認可要求を受けて、続き（ログインなど）に送る（op.Authorize が保存と送信を行う）。
// request_uri（PAR）が来たら、押し付けられた要求の中身に置き換える（前の経路の値は見ない。06-FR-03）。
func (h *Handler) authorize(w http.ResponseWriter, r *http.Request) {
	ctx := op.ContextWithIssuer(r.Context(), h.Issuer)
	r = r.WithContext(ctx)
	if err := r.ParseForm(); err != nil {
		op.RequestError(w, r, oidc.ErrInvalidRequest().WithDescription("cannot parse form"), nil)
		return
	}
	pushed := false
	if r.Form.Has("request_uri") {
		q, err := h.Svc.UsePushed(ctx, r.Form.Get("request_uri"), r.Form.Get("client_id"))
		if err != nil {
			h.reqErr(w, r, err)
			return
		}
		// 登録チケットの招待（PAR で検査に通ったもの）は、この認可要求の作成に渡す。query には残さない
		if inv := q.Get(app.SignupPushedParam); inv != "" {
			ctx = app.WithSignupInvite(ctx, inv)
			q.Del(app.SignupPushedParam)
		}
		next, err := http.NewRequestWithContext(ctx, http.MethodGet, PathAuthorize+"?"+q.Encode(), nil)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		r, pushed = next, true
	} else if r.Form.Has(app.SignupTicketParam) {
		// 登録チケットは PAR（認証つき）でだけ受ける（決定 6）
		h.reqErr(w, r, oidc.ErrInvalidRequest().WithDescription("signup_ticket is accepted only in a pushed authorization request"))
		return
	}
	op.Authorize(w, r, authorizer{Provider: h.provider, svc: h.Svc, pushed: pushed})
}

// par は PAR（RFC 9126。06-FR-03）。クライアントを確かめ、要求を検査して保存し、request_uri を返す。
func (h *Handler) par(w http.ResponseWriter, r *http.Request) {
	ctx := op.ContextWithIssuer(r.Context(), h.Issuer)
	r = r.WithContext(ctx)
	if err := r.ParseForm(); err != nil {
		h.reqErr(w, r, oidc.ErrInvalidRequest().WithDescription("cannot parse form"))
		return
	}
	if r.PostForm.Has("request_uri") {
		h.reqErr(w, r, oidc.ErrInvalidRequest().WithDescription("request_uri is not allowed in a pushed request"))
		return
	}
	cl, err := h.Svc.AuthenticateClient(ctx, credentialsOf(r), h.audiences())
	if err != nil {
		h.reqErr(w, r, err)
		return
	}
	// 登録チケット（KOS の署名つき招待）。認証に通ったクライアントの PAR だけで検査する（決定 6）。
	// 検査に通ったものの招待の id だけを、押し付けた要求に残す
	signupInvite := ""
	if r.PostForm.Has(app.SignupTicketParam) {
		signupInvite, err = h.Svc.CheckSignupTicket(ctx, cl, r.PostForm.Get(app.SignupTicketParam), []string{h.Issuer, app.SignupTicketAudience})
		if errors.Is(err, app.ErrSignupTicket) {
			h.signupProblem(w, r)
			return
		}
		if err != nil {
			h.fail(w, r, err)
			return
		}
	}
	// 認証の材料と登録チケットは押し付けた要求には残さない（招待の id は検査の後に入れる）
	params := url.Values{}
	for k, v := range r.PostForm {
		if k == "client_secret" || k == "client_assertion" || k == "client_assertion_type" || k == app.SignupTicketParam || k == app.SignupPushedParam {
			continue
		}
		params[k] = v
	}
	params.Set("client_id", cl.ID)
	var authReq oidc.AuthRequest
	if err := h.provider.Decoder().Decode(&authReq, params); err != nil {
		h.reqErr(w, r, oidc.ErrInvalidRequest().WithDescription("cannot parse auth request"))
		return
	}
	if err := h.Svc.CheckAuthorize(ctx, &authReq); err != nil {
		h.reqErr(w, r, err)
		return
	}
	if signupInvite != "" {
		params.Set(app.SignupPushedParam, signupInvite)
	}
	uri, expiresIn, err := h.Svc.PushRequest(ctx, cl.ID, params.Encode())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"request_uri": uri, "expires_in": expiresIn})
}

// signupProblem は登録チケットが使えないときの応答（problem。type は signup-ticket-invalid）。
func (h *Handler) signupProblem(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "signup-ticket-invalid", "title": "the signup ticket is invalid, expired, or already used",
		"status": http.StatusBadRequest, "error": "invalid_request", "error_description": "signup_ticket is invalid"})
}

// audiences は private_key_jwt の aud に使ってよい値（発行者とトークンの口。06-FR-08）。
func (h *Handler) audiences() []string {
	return []string{h.Issuer, h.Issuer + PathToken}
}

// credentialsOf は要求のクライアント認証の材料を読む（client_secret_basic・private_key_jwt・公開のクライアント ID）。
// client_secret をフォームで送る方式（client_secret_post）は提供しない。
func credentialsOf(r *http.Request) app.ClientCredentials {
	cr := app.ClientCredentials{ClientID: r.PostForm.Get("client_id"), Assertion: r.PostForm.Get("client_assertion"),
		AssertionType: r.PostForm.Get("client_assertion_type")}
	if _, ok := r.PostForm["client_secret"]; ok {
		cr.Unsupported = true
	}
	if id, secret, ok := r.BasicAuth(); ok {
		basicID, _ := url.QueryUnescape(id)
		basicSecret, _ := url.QueryUnescape(secret)
		if cr.ClientID != "" && cr.ClientID != basicID {
			cr.Unsupported = true
		}
		cr.HasBasic, cr.BasicID, cr.BasicSecret = true, basicID, basicSecret
	}
	return cr
}

// reqErr はトークン・PAR の口の失敗を返す（protocol のエラーは JSON。それ以外は 500）。
func (h *Handler) reqErr(w http.ResponseWriter, r *http.Request, err error) {
	var oe *oidc.Error
	if errors.As(err, &oe) {
		op.RequestError(w, r, oe, nil)
		return
	}
	h.fail(w, r, err)
}

// token は /oauth2/token（authorization_code と refresh_token。06-FR-01・08・12・13）。
// クライアント認証（AuthenticateClient）を先に行い、認可コードの確かめ（一回限り・PKCE・redirect_uri・再利用の検知）と
// リフレッシュトークンの回転は自分で行う。ID トークンだけ zitadel/oidc で作る。
func (h *Handler) token(w http.ResponseWriter, r *http.Request) {
	ctx := op.ContextWithIssuer(r.Context(), h.Issuer)
	r = r.WithContext(ctx)
	if err := r.ParseForm(); err != nil {
		h.reqErr(w, r, oidc.ErrInvalidRequest().WithDescription("cannot parse form"))
		return
	}
	grant := r.PostForm.Get("grant_type")
	if grant != string(oidc.GrantTypeCode) && grant != string(oidc.GrantTypeRefreshToken) && grant != grantClientCredentials {
		h.reqErr(w, r, oidc.ErrUnsupportedGrantType().WithDescription("only authorization_code, refresh_token and client_credentials are supported"))
		return
	}
	cl, err := h.Svc.AuthenticateClient(ctx, credentialsOf(r), h.audiences())
	if err != nil {
		h.reqErr(w, r, err)
		return
	}
	if grant == grantClientCredentials {
		// サービスどうしの呼び出し（人のいないトークン。登録が service のクライアントだけ。06-FR-12 の例外）
		h.tokenServiceClient(w, r, cl)
		return
	}
	// DPoP（06-FR-14）。公開のクライアントは必ず証明を付ける。機密は任意（付いていれば検査する）
	jkt := ""
	if proof := r.Header.Values("DPoP"); len(proof) > 0 || cl.Kind == domain.KindPublic {
		if len(proof) > 1 {
			h.reqErr(w, r, &oidc.Error{ErrorType: "invalid_dpop_proof", Description: "more than one DPoP proof"})
			return
		}
		jkt, err = h.Svc.VerifyDPoP(ctx, first(proof), http.MethodPost, h.Issuer+PathToken, "")
		if err != nil {
			h.reqErr(w, r, err)
			return
		}
	}
	if grant == string(oidc.GrantTypeCode) {
		h.tokenCode(w, r, cl, jkt)
		return
	}
	h.tokenRefresh(w, r, cl, jkt)
}

// grantClientCredentials は OAuth の client_credentials（RFC 6749 4.4）。
const grantClientCredentials = "client_credentials"

// tokenServiceClient は service クライアントの client_credentials を処理する（リフレッシュトークンは出さない）。
func (h *Handler) tokenServiceClient(w http.ResponseWriter, r *http.Request, cl domain.Client) {
	scopes := strings.Fields(r.PostForm.Get("scope"))
	tok, ttl, err := h.Svc.IssueServiceToken(r.Context(), cl, scopes)
	if err != nil {
		h.reqErr(w, r, err)
		return
	}
	writeTokens(w, map[string]any{"access_token": tok, "token_type": "Bearer", "expires_in": int(ttl.Seconds()),
		"scope": strings.Join(scopes, " ")})
}

// first は値の一つ目（なければ空）。
func first(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

// tokenType は応答の token_type（束縛したら DPoP。RFC 9449）。
func tokenType(jkt string) string {
	if jkt != "" {
		return "DPoP"
	}
	return oidc.BearerToken
}

// tokenCode は認可コードの交換（06-FR-06・08・12・13）。
func (h *Handler) tokenCode(w http.ResponseWriter, r *http.Request, cl domain.Client, jkt string) {
	ctx := r.Context()
	code := r.PostForm.Get("code")
	if code == "" {
		h.reqErr(w, r, oidc.ErrInvalidRequest().WithDescription("code missing"))
		return
	}
	st := &app.Storage{S: h.Svc}
	authReq, err := st.AuthRequestByCode(ctx, code)
	if err != nil {
		h.reqErr(w, r, err)
		return
	}
	if authReq.GetClientID() != cl.ID {
		h.reqErr(w, r, oidc.ErrInvalidGrant().WithDescription("the code was issued to another client"))
		return
	}
	if authReq.GetRedirectURI() != r.PostForm.Get("redirect_uri") {
		h.reqErr(w, r, oidc.ErrInvalidGrant().WithDescription("redirect_uri does not match"))
		return
	}
	if !pkceOK(authReq.GetCodeChallenge(), r.PostForm.Get("code_verifier")) {
		h.reqErr(w, r, oidc.ErrInvalidGrant().WithDescription("code_verifier does not match"))
		return
	}
	reqID, err := uuid.Parse(authReq.GetID())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	access, exp, refresh, err := h.Svc.IssueCodeTokens(ctx, reqID, r.PostForm["resource"], jkt)
	if errors.Is(err, app.ErrNotAllowed) {
		h.reqErr(w, r, oidc.ErrInvalidGrant().WithDescription("the code cannot be exchanged"))
		return
	}
	if err != nil {
		h.reqErr(w, r, err)
		return
	}
	resp := map[string]any{
		"access_token": access,
		"token_type":   tokenType(jkt),
		"expires_in":   int64(time.Until(exp).Round(time.Second).Seconds()),
		"scope":        strings.Join(authReq.GetScopes(), " "),
	}
	if refresh != "" {
		resp["refresh_token"] = refresh
	}
	if slices.Contains(authReq.GetScopes(), oidc.ScopeOpenID) {
		idTok, err := op.CreateIDToken(ctx, h.Issuer, authReq, app.IDTokenLifetime, access, code, h.provider.Storage(), app.ClientView(cl))
		if err != nil {
			h.fail(w, r, err)
			return
		}
		resp["id_token"] = idTok
	}
	writeTokens(w, resp)
}

// tokenRefresh はリフレッシュトークンの回転（06-FR-13）。resource（RFC 8707）で aud を決められる。
func (h *Handler) tokenRefresh(w http.ResponseWriter, r *http.Request, cl domain.Client, jkt string) {
	token := r.PostForm.Get("refresh_token")
	if token == "" {
		h.reqErr(w, r, oidc.ErrInvalidRequest().WithDescription("refresh_token missing"))
		return
	}
	var scopes []string
	if sc := strings.Fields(r.PostForm.Get("scope")); len(sc) > 0 {
		scopes = sc
	}
	refresh, access, exp, got, err := h.Svc.RotateRefresh(r.Context(), cl, token, r.PostForm["resource"], scopes, jkt)
	if err != nil {
		h.reqErr(w, r, err)
		return
	}
	writeTokens(w, map[string]any{
		"access_token":  access,
		"token_type":    tokenType(jkt),
		"expires_in":    int64(time.Until(exp).Round(time.Second).Seconds()),
		"refresh_token": refresh,
		"scope":         strings.Join(got, " "),
	})
}

func writeTokens(w http.ResponseWriter, body map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(body)
}

// pkceOK は code_verifier が認可要求の code_challenge（S256 だけ。06-FR-02）と合うかを、時間が一定の比較で確かめる。
func pkceOK(ch *oidc.CodeChallenge, verifier string) bool {
	if ch == nil || ch.Method != oidc.CodeChallengeMethodS256 || len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	return subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(ch.Challenge)) == 1
}

// errRequest は認可のエラーを返すための、要求の最小の形（リダイレクトの先・状態）。
type errRequest struct{ redirect, state string }

func (e errRequest) GetRedirectURI() string             { return e.redirect }
func (e errRequest) GetResponseType() oidc.ResponseType { return oidc.ResponseTypeCode }
func (e errRequest) GetState() string                   { return e.state }

// continueAuth は認可要求の続き。ログインの状態に応じて、ログイン・再認証・2要素目へ送るか、認可コードを返す（06-FR-07）。
func (h *Handler) continueAuth(w http.ResponseWriter, r *http.Request) {
	// エラーの応答にも iss を付ける（RFC 9207。06-FR-05）
	r = r.WithContext(op.ContextWithIssuer(r.Context(), h.Issuer))
	ctx := r.Context()
	id, err := uuid.Parse(r.URL.Query().Get("id"))
	if err != nil {
		http.Error(w, "this request cannot be handled", http.StatusBadRequest)
		return
	}
	login, err := h.Svc.Sessions.Current(ctx)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	row, decision, err := h.Svc.Decide(ctx, id, login)
	if errors.Is(err, app.ErrNotFound) || errors.Is(err, app.ErrConflict) {
		http.Error(w, "this sign-in request has expired; start again from the application", http.StatusBadRequest)
		return
	}
	if err != nil {
		h.fail(w, r, err)
		return
	}
	self := PathContinue + "?id=" + id.String()
	switch decision {
	case app.DecisionLogin, app.DecisionReauth:
		h.redirectLogin(w, r, PathLogin, self)
	case app.DecisionStepUp:
		// RP が acr_values=aal2 を求めるが、今のログインは aal1。ログインの画面から2つ目の要素でログインし直す
		// （新しいセッションになる。/login/second-factor はログインの途中の状態が要るので、ここからは直接送らない）
		q := url.Values{"next": {self}, "aal": {"2"}}
		http.Redirect(w, r, h.spaURL(PathLogin)+"?"+q.Encode(), http.StatusFound)
	case app.DecisionConsent:
		// 同意の画面（SPA）。答えたら /api/v1/oauth2/consent で、認可の結果の URL をもらう（06-FR-30）
		http.Redirect(w, r, h.spaURL(PathConsent)+"?id="+id.String(), http.StatusFound)
	case app.DecisionLoginRequired:
		h.authError(w, r, row, oidc.ErrLoginRequired())
	case app.DecisionInteractionRequired:
		h.authError(w, r, row, oidc.ErrInteractionRequired())
	case app.DecisionConsentRequired:
		h.authError(w, r, row, &oidc.Error{ErrorType: "consent_required", Description: "the user has not consented to this client"})
	case app.DecisionIssue:
		code, row, err := h.Svc.IssueCode(ctx, id, *login)
		if errors.Is(err, app.ErrNotAllowed) {
			h.authError(w, r, row, oidc.ErrAccessDenied())
			return
		}
		if errors.Is(err, app.ErrConflict) || errors.Is(err, app.ErrNotFound) {
			http.Error(w, "this sign-in request has expired; start again from the application", http.StatusBadRequest)
			return
		}
		if err != nil {
			h.fail(w, r, err)
			return
		}
		h.redirectCode(w, r, row, code)
	default:
		h.fail(w, r, errors.New("oidc: unknown decision"))
	}
}

// spaURL は SPA の画面の URL（SPA の origin + path）。SPA の origin が空なら相対の経路のまま。
// TODO: 画面は SPA と同じ origin（AUTH_URL）に置く。IdP の origin（accounts.）へ移すときは spaOrigin を外す。
func (h *Handler) spaURL(path string) string { return h.spaOrigin + path }

// redirectLogin はログインの画面へ送る。戻り先（next）は、この続きの相対の経路だけ。
func (h *Handler) redirectLogin(w http.ResponseWriter, r *http.Request, path, next string) {
	q := url.Values{"next": {next}}
	http.Redirect(w, r, h.spaURL(path)+"?"+q.Encode(), http.StatusFound)
}

// redirectCode は認可コードを redirect_uri に返す（state と iss を付ける。06-FR-05）。
func (h *Handler) redirectCode(w http.ResponseWriter, r *http.Request, row app.AuthRequestRow, code string) {
	resp := &op.CodeResponseType{Code: code, State: row.Params.State}
	loc, err := op.AuthResponseURLWithIssuer(row.Params.RedirectURI, oidc.ResponseTypeCode, "", resp, h.provider.Encoder(), h.Issuer)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	http.Redirect(w, r, loc, http.StatusFound)
}

// authError は認可のエラーを返す（redirect_uri が登録済みなら、そこへ送る）。
func (h *Handler) authError(w http.ResponseWriter, r *http.Request, row app.AuthRequestRow, err error) {
	op.AuthRequestError(w, r, errRequest{redirect: row.Params.RedirectURI, state: row.Params.State}, err, authorizer{Provider: h.provider, svc: h.Svc})
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	if h.Log != nil {
		h.Log.ErrorContext(r.Context(), "oidc", "err", err)
	}
	http.Error(w, "something went wrong on the server", http.StatusInternalServerError)
}

// discovery は Discovery の文書（06-FR-03・08・11・13 を含む）。
func (h *Handler) discovery(w http.ResponseWriter, r *http.Request) {
	doc := map[string]any{
		"issuer":                                           h.Issuer,
		"authorization_endpoint":                           h.Issuer + PathAuthorize,
		"token_endpoint":                                   h.Issuer + PathToken,
		"pushed_authorization_request_endpoint":            h.Issuer + PathPAR,
		"userinfo_endpoint":                                h.Issuer + PathUserinfo,
		"jwks_uri":                                         h.Issuer + PathJWKS,
		"response_types_supported":                         []string{"code"},
		"response_modes_supported":                         []string{"query"},
		"grant_types_supported":                            []string{"authorization_code", "refresh_token"},
		"subject_types_supported":                          []string{"public", "pairwise"},
		"id_token_signing_alg_values_supported":            []string{"ES256"},
		"token_endpoint_auth_methods_supported":            []string{domain.AuthMethodBasic, domain.AuthMethodJWT, domain.AuthMethodNone},
		"token_endpoint_auth_signing_alg_values_supported": []string{"ES256", "RS256", "PS256"},
		// 機密は PAR を必須にする（クライアントごとの登録）。この値は OP 全体では false（公開クライアントは PAR なしでも使える）
		"require_pushed_authorization_requests":          false,
		"code_challenge_methods_supported":               []string{"S256"},
		"scopes_supported":                               domain.SupportedScopes,
		"claims_supported":                               []string{"sub", "iss", "aud", "exp", "iat", "auth_time", "nonce", "amr", "acr", "sid", "name", "email", "email_verified", "kosensai:roles", "kosensai_signup"},
		"claims_parameter_supported":                     false,
		"request_parameter_supported":                    false,
		"request_uri_parameter_supported":                false,
		"authorization_response_iss_parameter_supported": true,
		// DPoP（06-FR-14）。公開のクライアントは必須、機密は任意
		"dpop_signing_alg_values_supported": app.DPoPAlgNames,
		// RP 起点のログアウト（06-FR-40）と Back-Channel Logout（06-FR-41）
		"end_session_endpoint":                 h.Issuer + PathEndSession,
		"backchannel_logout_supported":         true,
		"backchannel_logout_session_supported": true,
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age=300")
	_ = json.NewEncoder(w).Encode(doc)
}
