package app

import (
	"net/http"
	"strings"

	"github.com/fumikun/hr/libs/go/platform/httpx"
	authz "github.com/fumikun/hr/services/accounts/internal/authz/port"
	oidcapp "github.com/fumikun/hr/services/accounts/internal/oidc/app"
)

// serviceAuth は /api/v1/internal/ の入口。Authorization: Bearer の token（このサービスの at+jwt・aud accounts-internal）を
// 確かめ、サービスの主体を ctx に入れる。確かめられなければ 401（人の Cookie は使わない）。権限（スコープ）は authz が決める（09-FR-08）。
func serviceAuth(svc *oidcapp.Service, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, ok := bearerToken(r.Header.Get("Authorization"))
		var sp oidcapp.ServicePrincipal
		if ok {
			var err error
			sp, err = svc.VerifyServiceToken(r.Context(), raw)
			ok = err == nil
		}
		if !ok {
			w.Header().Set("WWW-Authenticate", `Bearer realm="accounts-internal"`)
			httpx.WriteProblem(w, r, http.StatusUnauthorized, "unauthorized", "a service token is required", "")
			return
		}
		ctx := authz.WithService(r.Context(), &authz.ServicePrincipal{ClientID: sp.ClientID, Scopes: sp.Scopes})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// bearerToken は "Bearer <token>" から token を取り出す。
func bearerToken(h string) (string, bool) {
	const p = "Bearer "
	if len(h) <= len(p) || !strings.EqualFold(h[:len(p)], p) {
		return "", false
	}
	return strings.TrimSpace(h[len(p):]), true
}
