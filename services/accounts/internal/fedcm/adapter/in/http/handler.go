// Package http は FedCM（SPEC-07）の HTTP の入口。IdP の設定・accounts・id_assertion・disconnect の各経路。
// CSRF の検査（Sec-Fetch-Site）はこの経路には当てない。代わりに Sec-Fetch-Dest: webidentity と Origin の照合で守る（07-FR-11）。
package http

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/services/accounts/internal/fedcm/app"
	"github.com/fumikun/hr/services/accounts/internal/fedcm/domain"
)

// 経路（SPEC-07 07-FR-01・02・03・05・08）
const (
	PathWellKnown  = "/.well-known/web-identity"
	PathConfig     = "/fedcm/config.json"
	PathAccounts   = "/fedcm/accounts"
	PathAssertion  = "/fedcm/assertion"
	PathDisconnect = "/fedcm/disconnect"
	// LoginPath は、ログインしていないときに FedCM が開く画面（07-FR-02）
	LoginPath = "/login?fedcm=1"
	// 固定の見た目（SPEC-18 のトークンから作るまでの値）
	brandBackground = "#1f3a5f"
	brandText       = "#ffffff"
	maxFormBytes    = 16 << 10
)

// Handler は FedCM の入口。Origin は IdP の公開の origin（発行者。ID_PUBLIC_ORIGIN）。
type Handler struct {
	Svc    *app.Service
	Origin string
	Log    *slog.Logger
}

// Register は経路を mux に登録する。
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+PathWellKnown, crossOrigin(h.wellKnown))
	mux.HandleFunc("GET "+PathConfig, crossOrigin(h.config))
	mux.HandleFunc("GET "+PathAccounts, crossOrigin(h.accounts))
	mux.HandleFunc("OPTIONS "+PathAccounts, crossOrigin(h.preflight))
	mux.HandleFunc("POST "+PathAssertion, crossOrigin(h.assertion))
	mux.HandleFunc("OPTIONS "+PathAssertion, crossOrigin(h.preflight))
	mux.HandleFunc("POST "+PathDisconnect, crossOrigin(h.disconnect))
	mux.HandleFunc("OPTIONS "+PathDisconnect, crossOrigin(h.preflight))
}

// crossOrigin は FedCM の口の応答に CORP の cross-origin を付ける。ブラウザは RP のページから
// well-known・config.json・accounts などを別オリジンとして読むため、全体の既定の same-origin だと止まる（SPEC-07）。
// 読み取りの可否は CORS（と Sec-Fetch-Dest: webidentity の検査）に任せる。
func crossOrigin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
		next(w, r)
	}
}

// wellKnown は /.well-known/web-identity（07-FR-01）。登録可能ドメインの直下に置くのは、デプロイの側の仕事（docs/manual）。
func (h *Handler) wellKnown(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	writeJSON(w, http.StatusOK, map[string]any{"provider_urls": []string{h.Origin + PathConfig}})
}

// config は IdP の設定ファイル（07-FR-02）。
func (h *Handler) config(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	writeJSON(w, http.StatusOK, map[string]any{
		"accounts_endpoint":     h.Origin + PathAccounts,
		"id_assertion_endpoint": h.Origin + PathAssertion,
		"login_url":             LoginPath,
		"disconnect_endpoint":   h.Origin + PathDisconnect,
		"branding": map[string]any{
			"background_color": brandBackground,
			"color":            brandText,
		},
	})
}

// accounts は、ログイン中の人のアカウント（07-FR-03・04）。
func (h *Handler) accounts(w http.ResponseWriter, r *http.Request) {
	if !h.webIdentity(w, r) {
		return
	}
	ctx := r.Context()
	h.cors(w, r)
	accs, err := h.Svc.ListAccounts(ctx)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(accs))
	for _, a := range accs {
		out = append(out, map[string]any{"id": a.ID.String(), "name": a.Name, "email": a.Email,
			"approved_clients": a.ApprovedClients})
	}
	noStore(w)
	writeJSON(w, http.StatusOK, map[string]any{"accounts": out})
}

// assertion は id_assertion（07-FR-05〜07）。応答は token（認可コード）か continue_on。
func (h *Handler) assertion(w http.ResponseWriter, r *http.Request) {
	if !h.webIdentity(w, r) {
		return
	}
	if !h.form(w, r) {
		return
	}
	ctx := r.Context()
	h.cors(w, r)
	res, err := h.Svc.Assertion(ctx, app.AssertionInput{
		Origin:              r.Header.Get("Origin"),
		AccountID:           r.PostForm.Get("account_id"),
		ClientID:            r.PostForm.Get("client_id"),
		Nonce:               r.PostForm.Get("nonce"),
		DisclosureTextShown: r.PostForm.Get("disclosure_text_shown") == "true",
		Params:              r.PostForm.Get("params"),
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	noStore(w)
	// 人はこの Kosensai ID にログインしている（Login Status API。成功の応答は logged-in を付ける・07-FR-09）
	w.Header().Set("Set-Login", "logged-in")
	if res.ContinueOn != "" {
		writeJSON(w, http.StatusOK, map[string]any{"continue_on": res.ContinueOn})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": res.Token})
}

// disconnect は、本人のクライアントへの同意を取り消す（07-FR-08）。
func (h *Handler) disconnect(w http.ResponseWriter, r *http.Request) {
	if !h.webIdentity(w, r) {
		return
	}
	if !h.form(w, r) {
		return
	}
	ctx := r.Context()
	h.cors(w, r)
	id, err := h.Svc.Disconnect(ctx, r.Header.Get("Origin"), r.PostForm.Get("account_id"), r.PostForm.Get("client_id"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	noStore(w)
	writeJSON(w, http.StatusOK, map[string]any{"account_id": id})
}

// preflight は CORS の前の確認に答える。許可オリジンだけ、資格情報つきの応答を許す。
func (h *Handler) preflight(w http.ResponseWriter, r *http.Request) {
	h.cors(w, r)
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.Header().Set("Access-Control-Max-Age", "600")
	w.WriteHeader(http.StatusNoContent)
}

// webIdentity は Sec-Fetch-Dest が webidentity の要求だけ通す（07-FR-03・05）。違えば 403。
func (h *Handler) webIdentity(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Dest") != "webidentity" {
		httpx.WriteProblem(w, r, http.StatusForbidden, "forbidden", "this endpoint is for FedCM requests only", "")
		return false
	}
	return true
}

// form は本文のフォームを読む（上限つき）。
func (h *Handler) form(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid-request", "the submitted content is invalid", "")
		return false
	}
	return true
}

// cors は、Origin が許可オリジンのどれかのときだけ、資格情報つきの CORS の応答を付ける（07-FR-05）。
func (h *Handler) cors(w http.ResponseWriter, r *http.Request) {
	o := r.Header.Get("Origin")
	if o == "" {
		return
	}
	ok, err := h.Svc.AllowedOrigin(r.Context(), o)
	if err != nil {
		if h.Log != nil {
			h.Log.ErrorContext(r.Context(), "fedcm: origin", "err", err)
		}
		return
	}
	if !ok {
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", o)
	w.Header().Set("Access-Control-Allow-Credentials", "true")
	w.Header().Add("Vary", "Origin")
	// FedCM の応答は、他のサイトの読み取りを CORP で止めない（CORS の判定に任せる）
	w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
}

// fail は失敗を問題の応答に変える。
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	noStore(w)
	switch {
	case errors.Is(err, domain.ErrUnauthenticated):
		httpx.WriteProblem(w, r, http.StatusUnauthorized, "unauthenticated", "sign in first", "")
	case errors.Is(err, domain.ErrForbidden):
		httpx.WriteProblem(w, r, http.StatusForbidden, "forbidden", "this request is not allowed", "")
	case errors.Is(err, domain.ErrInvalidRequest):
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid-request", "the submitted content is invalid", "")
	default:
		if h.Log != nil {
			h.Log.ErrorContext(r.Context(), "fedcm", "err", err, "request_id", httpx.RequestID(r.Context()))
		}
		httpx.WriteProblem(w, r, http.StatusInternalServerError, "internal", "something went wrong on the server", "")
	}
}

func noStore(w http.ResponseWriter) { w.Header().Set("Cache-Control", "no-store") }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
