package app

import (
	"net/http"
	"net/url"
)

// registerLegacyMap は旧 URL（Hono のマップの印・運営データ・変更の通知）を、Go の API の URL に書き換えて届ける
// （SPEC-16 16-FR-30〜32）。
// 変更の通知（SSE）は、ほかのサイトからの要求を受けない（Sec-Fetch-Site と Origin の検査）。
func registerLegacyMap(mux *http.ServeMux, apiH http.Handler, own string) {
	fixed := func(to string) http.Handler {
		return rewriteFunc(apiH, func(*http.Request) string { return to })
	}
	byID := func(r *http.Request) string {
		return "/api/v1/map/markers/" + url.PathEscape(r.PathValue("id"))
	}
	mux.Handle("GET /api/app/map/markers", fixed("/api/v1/map/markers"))
	mux.Handle("GET /api/app/map/ops", fixed("/api/v1/map/ops"))
	mux.Handle("GET /api/app/map/events", mapEventsGuard(own, fixed("/api/v1/map/events")))
	mux.Handle("POST /api/admin/map/markers", fixed("/api/v1/map/markers"))
	mux.Handle("PUT /api/admin/map/markers/{id}", rewriteFunc(apiH, byID))
	mux.Handle("DELETE /api/admin/map/markers/{id}", rewriteFunc(apiH, byID))
}

// mapEventsGuard は、ほかのサイトからの変更の通知の要求を 403 にする（Hono は検査していなかったが、
// 認証の Cookie で別のサイトから接続数を使い切られないように）。自分のサイトの画面は Origin を送らないか、同じ値を送る。
func mapEventsGuard(own string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s := r.Header.Get("Sec-Fetch-Site"); s != "" && s != "same-origin" && s != "none" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != own {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
