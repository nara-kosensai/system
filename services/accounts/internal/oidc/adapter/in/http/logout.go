package http

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/fumikun/hr/services/accounts/internal/oidc/app"
)

// userinfo は UserInfo（06-FR-14・21）。DPoP で来たら証明を検査し、ライブラリに Bearer として渡す。
// 鍵に束縛されたトークンを Bearer で出すのは拒む（盗まれても使えないように）。
func (h *Handler) userinfo(w http.ResponseWriter, r *http.Request) {
	ctx := op.ContextWithIssuer(r.Context(), h.Issuer)
	r = r.WithContext(ctx)
	scheme, tok, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	tok = strings.TrimSpace(tok)
	switch {
	case strings.EqualFold(scheme, "DPoP"):
		jkt, found, err := h.Svc.BoundJKT(ctx, tok)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if !found || jkt == "" {
			unauthorized(w, "DPoP", "invalid_token")
			return
		}
		got, err := h.Svc.VerifyDPoP(ctx, first(r.Header.Values("DPoP")), r.Method, h.Issuer+PathUserinfo, tok)
		if err != nil {
			var oe *oidc.Error
			if errors.As(err, &oe) {
				unauthorized(w, "DPoP", "invalid_dpop_proof")
				return
			}
			h.fail(w, r, err)
			return
		}
		if got != jkt {
			unauthorized(w, "DPoP", "invalid_dpop_proof")
			return
		}
		r.Header.Set("Authorization", "Bearer "+tok)
	case strings.EqualFold(scheme, "Bearer"):
		jkt, found, err := h.Svc.BoundJKT(ctx, tok)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if found && jkt != "" {
			unauthorized(w, "DPoP", "invalid_token")
			return
		}
	}
	h.provider.ServeHTTP(w, r)
}

// unauthorized は 401 を返す（RFC 9449 の WWW-Authenticate）。
func unauthorized(w http.ResponseWriter, scheme, code string) {
	w.Header().Set("WWW-Authenticate", fmt.Sprintf(`%s error="%s"`, scheme, code))
	http.Error(w, "access token invalid", http.StatusUnauthorized)
}

// endSession は RP 起点のログアウト（06-FR-40）。GET と POST。id_token_hint のセッションを終え、
// 登録の post_logout_redirect_uri へ state を付けて送る。戻り先がなければ、ログアウト済みの画面へ送る。
func (h *Handler) endSession(w http.ResponseWriter, r *http.Request) {
	ctx := op.ContextWithIssuer(r.Context(), h.Issuer)
	r = r.WithContext(ctx)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "cannot parse form", http.StatusBadRequest)
		return
	}
	loc, err := h.Svc.EndSession(ctx, app.EndSessionRequest{
		IDTokenHint:           r.Form.Get("id_token_hint"),
		ClientID:              r.Form.Get("client_id"),
		PostLogoutRedirectURI: r.Form.Get("post_logout_redirect_uri"),
	})
	if err != nil {
		var oe *oidc.Error
		if errors.As(err, &oe) {
			http.Error(w, oe.Description, http.StatusBadRequest)
			return
		}
		h.fail(w, r, err)
		return
	}
	if loc == "" {
		http.Redirect(w, r, h.spaURL(PathLoggedOut), http.StatusFound)
		return
	}
	u, err := url.Parse(loc)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	q := u.Query()
	if state := r.Form.Get("state"); state != "" {
		q.Set("state", state)
	}
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}
