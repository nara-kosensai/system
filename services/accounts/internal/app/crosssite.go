package app

import (
	"net/http"
	"strings"
)

// 経路の定数（OIDC の口・FedCM の口）
const (
	pathOIDCAuthorize  = "/oauth2/authorize"
	pathOIDCEndSession = "/oauth2/end_session"
	fedcmAssertionPath = "/fedcm/assertion"
)

// crossSiteCookieless は、Cookie を使わない（クライアントの認証やトークンで呼ぶ）ので、別サイトから呼ばれてよい口。
// ブラウザだけで動く RP（CORS）が呼ぶことがある。
var crossSiteCookieless = map[string]bool{
	"/.well-known/openid-configuration": true,
	"/.well-known/web-identity":         true,
	"/oauth2/jwks":                      true,
	"/oauth2/token":                     true,
	"/oauth2/par":                       true,
	"/oauth2/revoke":                    true,
	"/oauth2/userinfo":                  true,
}

// refuseCrossSite は、別サイト（Sec-Fetch-Site: cross-site）からの要求を、許す形のものだけ通す（SPEC-07 07-FR-11、SPEC-19）。
// セッションの Cookie は FedCM のために SameSite=None で送られるので（web.Cookies）、SameSite=Lax だった時の防ぎを、
// 拒否の一覧ではなく許可の一覧で補う。別サイトから通すのは次だけ:
//   - Cookie を使わない口（crossSiteCookieless）
//   - FedCM の口（/fedcm/。中で Sec-Fetch-Dest: webidentity と Origin の照合で守る）
//   - トップレベルの GET の遷移（RP からの /oauth2/authorize・/oauth2/end_session、リンクなど）
//   - /saml/sso へのトップレベルの POST の遷移（SP の自動送信。応答は登録の ACS にしか届かない）
//
// 同じサイト（*.nara-kosensai.com）からの要求は、SameSite でも区別できないので、ここでは止めない
// （/api/v1 は SameOrigin が同じオリジンだけを通す）。Sec-Fetch-Site の無い要求（サーバー間・古いブラウザ）も通す。
func refuseCrossSite(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Sec-Fetch-Site") != "cross-site" || crossSiteAllowed(r) {
			next.ServeHTTP(w, r)
			return
		}
		http.Error(w, "requests from other sites are not accepted", http.StatusForbidden)
	})
}

func crossSiteAllowed(r *http.Request) bool {
	p := r.URL.Path
	if crossSiteCookieless[p] || strings.HasPrefix(p, "/fedcm/") {
		return true
	}
	navigate := r.Header.Get("Sec-Fetch-Mode") == "navigate"
	switch {
	case navigate && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		return true
	case navigate && r.Method == http.MethodPost && p == "/saml/sso":
		return true
	}
	return false
}
