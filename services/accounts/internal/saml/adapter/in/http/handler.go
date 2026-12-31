// Package samlhttp は SAML の IdP の HTTP の入口（メタデータと SSO。SPEC-08 08-FR-01・02）。
// 応答の本体は SPA が作る画面を経由するので、ここでは要求を受けて選択画面に送るだけ。
package samlhttp

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/fumikun/hr/services/accounts/internal/saml/app"
)

// maxSSOBody は AuthnRequest の本文の上限（1MB）。
const maxSSOBody = 1 << 20

// Handler は /saml/metadata と /saml/sso の HTTP の入口。
type Handler struct {
	Svc *app.Service
	Log *slog.Logger
	// SPAOrigin は選択画面（SPA）の origin（AUTH_URL）。ログインの画面と同じ origin なので、IdP の origin とは分けて送る
	SPAOrigin string
}

// Metadata は IdP のメタデータ（08-FR-02）。
func (h *Handler) Metadata(w http.ResponseWriter, r *http.Request) {
	b, err := h.Svc.Metadata(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/samlmetadata+xml; charset=utf-8")
	_, _ = w.Write(b)
}

// SSO は AuthnRequest を受ける（GET は HTTP-Redirect、POST は HTTP-POST）。受けたら選択画面に送る（08-FR-01・03）。
// 失敗のときは SAML の失敗応答を SP に返さず、短い文だけを返す（08-FR-21）。
func (h *Handler) SSO(w http.ResponseWriter, r *http.Request) {
	// POST の本文は小さい（AuthnRequest は数 KB）。API の本文の上限は経路の外なので、ここで抑える
	r.Body = http.MaxBytesReader(w, r.Body, maxSSOBody)
	id, err := h.Svc.Accept(r.Context(), r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	// TODO: 選択画面は SPA と同じ origin に置く。IdP の origin（accounts.）へ移すときは SPAOrigin を外す
	http.Redirect(w, r, h.SPAOrigin+"/saml/continue?p="+id.String(), http.StatusSeeOther) // #nosec G710 -- 送り先は設定の自分の origin と、こちらが作った ID
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, app.ErrUnavailable):
		http.Error(w, "SAML is not available", http.StatusServiceUnavailable)
	case errors.Is(err, app.ErrBadRequest):
		http.Error(w, "this request cannot be handled", http.StatusBadRequest)
	default:
		if h.Log != nil {
			h.Log.ErrorContext(r.Context(), "saml", "err", err)
		}
		http.Error(w, "something went wrong on the server", http.StatusInternalServerError)
	}
}
