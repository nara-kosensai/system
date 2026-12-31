// Package http は KOS の RP の入口（ログイン・再認証・ログアウト・Back-Channel Logout・アカウントのイベント）。
package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/rp/auth/app"
	"github.com/fumikun/hr/libs/go/rp/auth/domain"
	port "github.com/fumikun/hr/libs/go/rp/principal"
)

// 公開の経路（OIDC の Back-Channel Logout の受け口と、アカウントのイベントの受け口）
const (
	BackchannelPath = "/backchannel-logout"
	EventsPath      = "/internal/account-events"
	LoginPath       = "/api/v1/auth/login"
	ReauthPath      = "/api/v1/auth/reauth"
	// PhotoPath は Microsoft アカウントの写真の取り込み（同意つきのログインを始める。Entra と写真の保存があるときだけ登録する）
	PhotoPath  = "/api/v1/auth/photo"
	LogoutPath = "/api/v1/auth/logout"
	// JoinLoginPath は招待のリンクから登録を始める（登録チケットつきで Kosensai ID へ送る。KOS との契約 4）
	JoinLoginPath = "/api/v1/join/{code}/login"
	// JoinPagePath は招待コードを入力する画面（SPA）。使えないコードは、ここへ戻す
	JoinPagePath = "/join"
	// FedCM のログイン（SPEC-07 07-FR-10）。開始は要求を PAR で送って中身を返し、完了は ブラウザの得た認可コードを受ける
	FedCMStartPath    = "/api/v1/auth/fedcm/start"
	FedCMCompletePath = "/api/v1/auth/fedcm/complete"
)

// maxFedCMBody は FedCM の完了の本文の上限（認可コードだけ）
const maxFedCMBody = 4 << 10

// SignupStarter は、招待のリンクから登録を始めてよいかを確かめて、登録チケットを作る（invite が満たす）。
// 使えないリンクは app.ErrSignupUnusable を返す。
type SignupStarter interface {
	StartSignup(ctx context.Context, token string) (inviteID, ticket string, err error)
}

// sessionMaxAge は KOS のセッションの最長（identity の domain.SessionMaxAge と同じ値）
const sessionMaxAge = 14 * 24 * time.Hour

// maxEventBody は受けるトークンの本文の上限（64KB）
const maxEventBody = 64 << 10

// Handler は RP の HTTP の入口。
type Handler struct {
	Svc     *app.Service
	Cookies Cookies // Prefix は Cookie の名前の口（空なら hr。POS は pos）
	Log     *slog.Logger
	// Secure は https（__Host- の Cookie）かどうか
	Secure bool
	// TrustProxy は信用する前段のプロキシの段数（接続元の IP の決め方）
	TrustProxy int
	// Signup は招待のリンクから登録を始める（nil なら登録は受けない）
	Signup SignupStarter
}

// Register は KOS の経路を登録する。logout は CSRF（同じ origin）の検査を通す（sameOrigin）。
func (h *Handler) Register(mux *http.ServeMux, sameOrigin func(http.Handler) http.Handler) {
	mux.HandleFunc("GET "+LoginPath, h.login)
	mux.HandleFunc("GET "+ReauthPath, h.reauth)
	mux.HandleFunc("GET "+app.CallbackPath, h.callback)
	mux.HandleFunc("GET "+JoinLoginPath, h.joinLogin)
	mux.Handle("POST "+LogoutPath, sameOrigin(http.HandlerFunc(h.logout)))
	if h.entra() && h.Svc.Photos != nil {
		mux.HandleFunc("GET "+PhotoPath, h.photo)
	}
	if h.entra() {
		// Microsoft Entra ID に直接つなぐときは、Kosensai ID の経路（FedCM・Back-Channel・アカウントのイベント）を登録しない（404）
		return
	}
	mux.Handle("POST "+FedCMStartPath, sameOrigin(http.HandlerFunc(h.fedcmStart)))
	mux.Handle("POST "+FedCMCompletePath, sameOrigin(http.HandlerFunc(h.fedcmComplete)))
	mux.HandleFunc("POST "+BackchannelPath, h.backchannel)
	mux.HandleFunc("POST "+EventsPath, h.events)
}

// RegisterSignIn は、ログインだけを持つ RP（POS）の経路を登録する: ログイン・戻り・FedCM・ログアウト・Back-Channel Logout。
// 再認証・招待・アカウントのイベントは持たない（SPEC-21 21-FR-91。KOS との契約の 3〜5 は KOS だけ）。
func (h *Handler) RegisterSignIn(mux *http.ServeMux, sameOrigin func(http.Handler) http.Handler) {
	mux.HandleFunc("GET "+LoginPath, h.login)
	mux.HandleFunc("GET "+app.CallbackPath, h.callback)
	mux.HandleFunc("GET "+ReauthPath, h.reauth) // 重い操作の前の再認証（21-FR-92）
	mux.Handle("POST "+LogoutPath, sameOrigin(http.HandlerFunc(h.logout)))
	if h.entra() {
		// Entra に直接つなぐときは、FedCM と Back-Channel Logout を登録しない（404）
		return
	}
	mux.Handle("POST "+FedCMStartPath, sameOrigin(http.HandlerFunc(h.fedcmStart)))
	mux.Handle("POST "+FedCMCompletePath, sameOrigin(http.HandlerFunc(h.fedcmComplete)))
	mux.HandleFunc("POST "+BackchannelPath, h.backchannel)
}

func (h *Handler) preName() string {
	name := cookiePrefix(h.Cookies.Prefix) + "_rp"
	if h.Secure {
		return "__Host-" + name
	}
	return name
}

// cookiePrefix は Cookie の名前の口（空なら hr）。
func cookiePrefix(p string) string {
	if p == "" {
		return "hr"
	}
	return p
}

func (h *Handler) setPre(w http.ResponseWriter, tok string) {
	// #nosec G124 -- Secure は https のときだけ（開発の http では付けられない）。HttpOnly・SameSite は付けている
	http.SetCookie(w, &http.Cookie{Name: h.preName(), Value: tok, Path: "/", HttpOnly: true, Secure: h.Secure,
		SameSite: http.SameSiteLaxMode, MaxAge: int((10 * time.Minute).Seconds())})
}

func (h *Handler) clearPre(w http.ResponseWriter) {
	// #nosec G124 -- Secure は https のときだけ（開発の http では付けられない）。HttpOnly・SameSite は付けている
	http.SetCookie(w, &http.Cookie{Name: h.preName(), Value: "", Path: "/", HttpOnly: true, Secure: h.Secure,
		SameSite: http.SameSiteLaxMode, MaxAge: -1})
}

func (h *Handler) meta(r *http.Request) port.Meta {
	return port.Meta{IP: clientIP(r, h.TrustProxy), UserAgent: r.UserAgent(), RequestID: httpx.RequestID(r.Context())}
}

// Cookies はセッションの Cookie（identity の web と同じ名前と属性。Secure のとき __Host-。Prefix は口の名前: hr か pos）。
type Cookies struct {
	Secure bool
	Prefix string
}

func (c Cookies) name() string {
	if c.Secure {
		return "__Host-" + cookiePrefix(c.Prefix) + "_session"
	}
	return cookiePrefix(c.Prefix) + "_session"
}

// SetSession はセッションの Cookie を書く（HttpOnly・SameSite=Lax・Path=/）。
func (c Cookies) SetSession(w http.ResponseWriter, tok string) {
	// #nosec G124 -- Secure は https のときだけ（開発の http では付けられない）。HttpOnly・SameSite は付けている
	http.SetCookie(w, &http.Cookie{Name: c.name(), Value: tok, Path: "/", HttpOnly: true, Secure: c.Secure,
		SameSite: http.SameSiteLaxMode, MaxAge: int(sessionMaxAge.Seconds())})
}

// ClearSession はセッションの Cookie を消す。
func (c Cookies) ClearSession(w http.ResponseWriter) {
	// #nosec G124 -- Secure は https のときだけ（開発の http では付けられない）。HttpOnly・SameSite は付けている
	http.SetCookie(w, &http.Cookie{Name: c.name(), Value: "", Path: "/", HttpOnly: true, Secure: c.Secure,
		SameSite: http.SameSiteLaxMode, MaxAge: -1})
}

// clientIP は接続元の IP（trust 段の前段のプロキシを信用するとき、X-Forwarded-For の右から trust 番目）。
func clientIP(r *http.Request, trust int) string {
	if trust > 0 {
		var hops []string
		for _, v := range r.Header.Values("X-Forwarded-For") {
			for _, h := range strings.Split(v, ",") {
				if h = strings.TrimSpace(h); h != "" {
					hops = append(hops, h)
				}
			}
		}
		if i := len(hops) - trust; i >= 0 && i < len(hops) {
			if ip := net.ParseIP(hops[i]); ip != nil {
				return ip.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// login は Kosensai ID へ送る（ログインの開始）。next は KOS の中のパスだけ（既定 /）。
func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	h.begin(w, r, nil, false)
}

// reauth は再認証（max_age=0）。acr=aal2 なら2要素を求める。ログインしていなければログインへ。
func (h *Handler) reauth(w http.ResponseWriter, r *http.Request) {
	p := port.PrincipalFrom(r.Context())
	if p == nil {
		h.begin(w, r, nil, false)
		return
	}
	sid := p.SessionID
	h.begin(w, r, &sid, r.URL.Query().Get("acr") == string(domain.ACRAAL2))
}

func (h *Handler) begin(w http.ResponseWriter, r *http.Request, reauth *uuid.UUID, aal2 bool) {
	authURL, pre, err := h.Svc.Begin(r.Context(), r.URL.Query().Get("next"), reauth, aal2)
	if err != nil {
		h.Log.ErrorContext(r.Context(), "auth: begin", "err", err)
		httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "identity-unavailable", "sign-in is temporarily unavailable", "")
		return
	}
	h.setPre(w, pre)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, authURL, http.StatusFound) // #nosec G710 -- 送り先は設定の Kosensai ID の authorize（discovery から作る）
}

// photo は写真の同意つきのログインを始める（ログインしていなければ、ふつうのログインへ）。
// 戻りは next に photo= をつけて返す（セッションには触れない）。
func (h *Handler) photo(w http.ResponseWriter, r *http.Request) {
	p := port.PrincipalFrom(r.Context())
	if p == nil {
		h.begin(w, r, nil, false)
		return
	}
	if p.Impersonator != nil {
		// 代理操作の中では、写真の同意は始めない（同意するのは本人。管理者の Microsoft のアカウントで取り込ませないため）
		http.Redirect(w, r, app.WithQuery(app.SafeNext(r.URL.Query().Get("next")), "photo", "failed"), http.StatusFound) // #nosec G710 -- SafeNext を通した同じオリジンのパス
		return
	}
	authURL, pre, err := h.Svc.BeginPhoto(r.Context(), p.PersonID, r.URL.Query().Get("next"))
	if err != nil {
		h.Log.ErrorContext(r.Context(), "auth: photo begin", "err", err)
		http.Redirect(w, r, app.WithQuery(app.SafeNext(r.URL.Query().Get("next")), "photo", "failed"), http.StatusFound) // #nosec G710 -- SafeNext を通した同じオリジンのパス
		return
	}
	h.setPre(w, pre)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, authURL, http.StatusFound) // #nosec G710 -- 送り先は設定の Microsoft Entra ID の authorize（設定の URL から作る）
}

// callback は Kosensai ID からの戻り。成功すれば KOS のセッションを作り（または再認証を写し）、next へ戻す。
func (h *Handler) callback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	h.clearPre(w)
	w.Header().Set("Cache-Control", "no-store")
	preTok := ""
	if ck, err := r.Cookie(h.preName()); err == nil {
		preTok = ck.Value
	}
	if q.Get("error") != "" && h.Svc.Photos != nil {
		// 写真の同意が拒まれた（学校で許可されていないなど）。写真の要求なら、next へ戻す（セッションには触れない）
		if next, ok, err := h.Svc.PhotoDenied(r.Context(), preTok, q.Get("state")); err == nil && ok {
			http.Redirect(w, r, next, http.StatusFound) // #nosec G710 -- SafeNext を通した同じオリジンのパス
			return
		} else if err != nil {
			h.Log.ErrorContext(r.Context(), "auth: photo denied", "err", err)
		}
	}
	if q.Get("error") != "" || q.Get("code") == "" {
		http.Redirect(w, r, h.Svc.LoginPageURL()+"?error=sign-in", http.StatusFound)
		return
	}
	res, err := h.Svc.Callback(r.Context(), preTok, q.Get("state"), q.Get("code"), h.meta(r))
	if err != nil {
		if errors.Is(err, app.ErrOPUnavailable) {
			h.Log.ErrorContext(r.Context(), "auth: callback", "err", err)
			http.Redirect(w, r, h.Svc.LoginPageURL()+"?error=unavailable", http.StatusFound)
			return
		}
		h.Log.ErrorContext(r.Context(), "auth: callback", "err", err)
		httpx.WriteProblem(w, r, http.StatusInternalServerError, "internal", "something went wrong on the server", "")
		return
	}
	if res.Failure != "" {
		http.Redirect(w, r, h.Svc.LoginPageURL()+"?error="+url.QueryEscape(res.Failure), http.StatusFound)
		return
	}
	if res.SessionToken != "" {
		h.Cookies.SetSession(w, res.SessionToken)
	}
	if res.PhotoURL != "" {
		// ログインは済んだので、続けて Microsoft アカウントの写真を取り込む（戻りは同じ callback で、next へ進む）
		h.setPre(w, res.PhotoPre)
		http.Redirect(w, r, res.PhotoURL, http.StatusFound) // #nosec G710 -- 送り先は設定の Microsoft Entra ID の authorize（設定の URL から作る）
		return
	}
	http.Redirect(w, r, res.Next, http.StatusFound)
}

// fedcmStart は FedCM のログインを始める（PAR で要求を送り、FedCM の要求の中身を返す。pre-login の Cookie を置く）。
// next は KOS の中のパス（既定 /）。CSRF は sameOrigin で検査する。
func (h *Handler) fedcmStart(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	req, pre, err := h.Svc.BeginFedCM(r.Context(), r.URL.Query().Get("next"))
	if err != nil {
		h.Log.ErrorContext(r.Context(), "auth: fedcm begin", "err", err)
		httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "identity-unavailable", "sign-in is temporarily unavailable", "")
		return
	}
	h.setPre(w, pre)
	writeJSON(w, http.StatusOK, req)
}

// fedcmComplete は FedCM で得た認可コードを受けて、Callback と同じ検証でセッションを作る。
// 成功は {next}（KOS のセッションの Cookie を置く）。失敗は 401 と {error}（画面がその理由を出す）。
func (h *Handler) fedcmComplete(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var in struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxFedCMBody)).Decode(&in); err != nil || in.Code == "" {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid-request", "the sign-in result is invalid", "")
		return
	}
	preTok := ""
	if ck, err := r.Cookie(h.preName()); err == nil {
		preTok = ck.Value
	}
	h.clearPre(w) // pre-login の状態は一度だけ使う
	res, err := h.Svc.CompleteFedCM(r.Context(), preTok, in.Code, h.meta(r))
	if err != nil {
		if errors.Is(err, app.ErrOPUnavailable) {
			h.Log.ErrorContext(r.Context(), "auth: fedcm complete", "err", err)
			httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "identity-unavailable", "the identity provider is unavailable", "")
			return
		}
		h.Log.ErrorContext(r.Context(), "auth: fedcm complete", "err", err)
		httpx.WriteProblem(w, r, http.StatusInternalServerError, "internal", "something went wrong on the server", "")
		return
	}
	if res.Failure != "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": res.Failure})
		return
	}
	if res.SessionToken != "" {
		h.Cookies.SetSession(w, res.SessionToken)
	}
	writeJSON(w, http.StatusOK, map[string]string{"next": res.Next})
}

// writeJSON は JSON の応答を書く。
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// joinLogin は、招待コードから登録を始める（Kosensai ID へ、登録チケットつきで送る）。
// 失敗したら、コードを入力する画面へ理由つきで戻す（コードは URL に残さない）。
func (h *Handler) joinLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	const unusable, unavailable = JoinPagePath + "?error=unusable", JoinPagePath + "?error=unavailable"
	if h.Signup == nil {
		http.Redirect(w, r, unavailable, http.StatusFound)
		return
	}
	inviteID, ticket, err := h.Signup.StartSignup(r.Context(), r.PathValue("code"))
	if errors.Is(err, app.ErrSignupUnusable) {
		http.Redirect(w, r, unusable, http.StatusFound)
		return
	}
	if err != nil {
		h.Log.ErrorContext(r.Context(), "auth: join start", "err", err)
		http.Redirect(w, r, unavailable, http.StatusFound)
		return
	}
	authURL, pre, err := h.Svc.BeginSignup(r.Context(), inviteID, ticket)
	if err != nil {
		h.Log.ErrorContext(r.Context(), "auth: join begin", "err", err)
		http.Redirect(w, r, unavailable, http.StatusFound)
		return
	}
	h.setPre(w, pre)
	http.Redirect(w, r, authURL, http.StatusFound) // #nosec G710 -- 送り先は設定の Kosensai ID の authorize（discovery から作る）
}

// logout は KOS のセッションを終え、Kosensai ID のログアウトへ送る（id_token_hint と戻り先）。
func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	m := h.meta(r)
	w.Header().Set("Cache-Control", "no-store")
	h.Cookies.ClearSession(w)
	p := port.PrincipalFrom(r.Context())
	if p == nil {
		http.Redirect(w, r, h.Svc.LoginPageURL(), http.StatusSeeOther)
		return
	}
	next, err := h.Svc.Logout(r.Context(), p, m)
	if err != nil {
		if errors.Is(err, app.ErrOPUnavailable) {
			// セッションは終えた。Kosensai ID のログアウトだけ送れなかった（口の画面に戻す）
			h.Log.ErrorContext(r.Context(), "auth: logout", "err", err)
			http.Redirect(w, r, h.Svc.LoginPageURL(), http.StatusSeeOther)
			return
		}
		httpx.WriteProblem(w, r, http.StatusInternalServerError, "internal", "something went wrong on the server", "")
		return
	}
	http.Redirect(w, r, next, http.StatusSeeOther) // #nosec G710 -- Kosensai ID の end_session（discovery から作る）か、SafeNext を通した同じオリジンのパス
}

// backchannel は Kosensai ID からの Back-Channel Logout（form の logout_token）。
func (h *Handler) backchannel(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if err := r.ParseForm(); err != nil {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid-request", "the form is invalid", "")
		return
	}
	raw := r.PostForm.Get("logout_token")
	err := h.Svc.BackchannelLogout(r.Context(), raw, h.meta(r))
	switch {
	case err == nil:
		w.WriteHeader(http.StatusOK)
	case errors.Is(err, domain.ErrInvalidToken), errors.Is(err, app.ErrReplay):
		// 仕様どおり 400（invalid_request）。送り手は作り直す（jti は毎回新しい）
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid-logout-token", "the logout token is not accepted", "")
	case errors.Is(err, app.ErrOPUnavailable):
		httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "identity-unavailable", "the identity provider is unavailable", "")
	default:
		h.Log.ErrorContext(r.Context(), "auth: backchannel logout", "err", err)
		httpx.WriteProblem(w, r, http.StatusInternalServerError, "internal", "something went wrong on the server", "")
	}
}

// events は Kosensai ID からのアカウントのイベント（application/jwt の本文）。重複は 200 で受ける（既に反映済み）。
func (h *Handler) events(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxEventBody))
	if err != nil {
		httpx.WriteProblem(w, r, http.StatusRequestEntityTooLarge, "too-large", "the event is too large", "")
		return
	}
	raw := strings.TrimSpace(string(b))
	_, applied, err := h.Svc.AccountEvent(r.Context(), raw, h.meta(r))
	switch {
	case err == nil:
		_ = applied
		w.WriteHeader(http.StatusOK)
	case errors.Is(err, domain.ErrInvalidToken):
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid-event", "the event is not accepted", "")
	case errors.Is(err, app.ErrOPUnavailable):
		httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "identity-unavailable", "the identity provider is unavailable", "")
	default:
		h.Log.ErrorContext(r.Context(), "auth: account event", "err", err)
		httpx.WriteProblem(w, r, http.StatusInternalServerError, "internal", "something went wrong on the server", "")
	}
}

// entra は、Microsoft Entra ID に直接つないでいるかを返す（Kosensai ID の経路を登録しないため）。
func (h *Handler) entra() bool { return h.Svc != nil && h.Svc.Entra != nil }
