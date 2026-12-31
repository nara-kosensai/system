package app

import (
	"net/http"
	"net/url"
)

// registerLegacyBuddycom は旧 URL（Hono の buddycom）を、Go の API の URL に書き換えて届ける（16-FR-10〜13）。
// パスワードを含む応答は圧縮しない（noCompressPrefixes と x-no-compress）。
func registerLegacyBuddycom(mux *http.ServeMux, apiH http.Handler) {
	fixed := func(to string) http.Handler {
		return rewriteFunc(apiH, func(*http.Request) string { return to })
	}
	byID := func(base string) http.Handler {
		return rewriteFunc(apiH, func(r *http.Request) string { return base + url.PathEscape(r.PathValue("id")) })
	}
	mux.Handle("GET /api/app/buddycom", fixed("/api/v1/me/buddycom"))
	mux.Handle("POST /api/app/buddycom/viewed", fixed("/api/v1/me/buddycom/viewed"))
	mux.Handle("POST /api/admin/buddycom/preview", fixed("/api/v1/admin/buddycom/preview"))
	mux.Handle("POST /api/admin/buddycom/import", fixed("/api/v1/admin/buddycom/import"))
	mux.Handle("GET /api/admin/buddycom/status", fixed("/api/v1/admin/buddycom/status"))
	mux.Handle("GET /api/admin/buddycom/users/{id}", byID("/api/v1/admin/buddycom/users/"))
	mux.Handle("PUT /api/admin/buddycom/users/{id}", byID("/api/v1/admin/buddycom/users/"))
	mux.Handle("GET /api/admin/buddycom/periods", fixed("/api/v1/admin/buddycom/periods"))
	mux.Handle("PUT /api/admin/buddycom/periods", fixed("/api/v1/admin/buddycom/periods"))
	mux.Handle("PUT /api/admin/buddycom/periods/{id}", byID("/api/v1/admin/buddycom/periods/"))
}
