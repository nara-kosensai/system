package app

import (
	"net/http"
	"net/url"
)

// registerLegacyShift は旧 URL（Hono の希望・受付期間・日程・受付設定・組織図）を、Go の API の URL に書き換えて届ける
// （SPEC-16 段5・16-FR-01。組織図は段3）。
func registerLegacyShift(mux *http.ServeMux, apiH http.Handler) {
	fixed := func(to string) http.Handler {
		return rewriteFunc(apiH, func(*http.Request) string { return to })
	}
	user := func(r *http.Request) string {
		return "/api/v1/admin/users/" + url.PathEscape(r.PathValue("id")) + "/availability"
	}
	mux.Handle("GET /api/app/availability", fixed("/api/v1/availability"))
	mux.Handle("PUT /api/app/availability", fixed("/api/v1/availability"))
	mux.Handle("GET /api/app/org-chart", fixed("/api/v1/org-chart"))
	mux.Handle("GET /api/app/me/profile", fixed("/api/v1/me/profile"))
	mux.Handle("GET /api/admin/settings/availability-period", fixed("/api/v1/admin/settings/availability-period"))
	mux.Handle("PUT /api/admin/settings/availability-period", fixed("/api/v1/admin/settings/availability-period"))
	mux.Handle("GET /api/admin/availability/status", fixed("/api/v1/admin/availability/status"))
	mux.Handle("GET /api/admin/users/{id}/availability", rewriteFunc(apiH, user))
	mux.Handle("PUT /api/admin/users/{id}/availability", rewriteFunc(apiH, user))
	mux.Handle("GET /api/admin/scopes", fixed("/api/v1/admin/scopes"))
	mux.Handle("PUT /api/admin/event-days", fixed("/api/v1/admin/event-days"))
	mux.Handle("PUT /api/admin/scopes/{type}/{id}", rewriteFunc(apiH, func(r *http.Request) string {
		return "/api/v1/admin/scopes/" + url.PathEscape(r.PathValue("type")) + "/" + url.PathEscape(r.PathValue("id"))
	}))
	mux.Handle("PUT /api/admin/org/leadership", fixed("/api/v1/admin/org/leadership"))
	// 部門・課・班・持ち場・枠の設定（管理者）と本人のシフト（段5の続き）。ID は数字でなければ Go が 404 にする
	byID := func(base, suffix string) http.Handler {
		return rewriteFunc(apiH, func(r *http.Request) string {
			return base + url.PathEscape(r.PathValue("id")) + suffix
		})
	}
	mux.Handle("GET /api/admin/departments", fixed("/api/v1/admin/departments"))
	mux.Handle("POST /api/admin/departments", fixed("/api/v1/admin/departments"))
	mux.Handle("PUT /api/admin/departments/{id}", byID("/api/v1/admin/departments/", ""))
	mux.Handle("DELETE /api/admin/departments/{id}", byID("/api/v1/admin/departments/", ""))
	mux.Handle("POST /api/admin/departments/{id}/units", byID("/api/v1/admin/departments/", "/units"))
	mux.Handle("POST /api/admin/departments/{id}/posts", byID("/api/v1/admin/departments/", "/posts"))
	mux.Handle("GET /api/admin/units", fixed("/api/v1/admin/units"))
	mux.Handle("PUT /api/admin/units/{id}", byID("/api/v1/admin/units/", ""))
	mux.Handle("DELETE /api/admin/units/{id}", byID("/api/v1/admin/units/", ""))
	mux.Handle("GET /api/admin/posts", fixed("/api/v1/admin/posts"))
	mux.Handle("PUT /api/admin/posts/{id}", byID("/api/v1/admin/posts/", ""))
	mux.Handle("DELETE /api/admin/posts/{id}", byID("/api/v1/admin/posts/", ""))
	mux.Handle("GET /api/admin/slots", fixed("/api/v1/admin/slots"))
	mux.Handle("POST /api/admin/slots/generate", fixed("/api/v1/admin/slots/generate"))
	mux.Handle("POST /api/admin/slots/copy", fixed("/api/v1/admin/slots/copy"))
	mux.Handle("PUT /api/admin/slots/{id}", byID("/api/v1/admin/slots/", ""))
	mux.Handle("DELETE /api/admin/slots", fixed("/api/v1/admin/slots"))
	mux.Handle("DELETE /api/admin/slots/{id}", byID("/api/v1/admin/slots/", ""))
	mux.Handle("GET /api/app/shifts", fixed("/api/v1/shifts"))
	// 割り当て（管理者）。旧 Hono の assign/routes.ts。/audit は別の経路
	mux.Handle("GET /api/admin/assign/run", fixed("/api/v1/admin/assign/run"))
	mux.Handle("POST /api/admin/assign/run", fixed("/api/v1/admin/assign/run"))
	mux.Handle("POST /api/admin/assign/run/{id}/apply", byID("/api/v1/admin/assign/run/", "/apply"))
	mux.Handle("DELETE /api/admin/assign/run/{id}/proposal", byID("/api/v1/admin/assign/run/", "/proposal"))
	mux.Handle("POST /api/admin/assign/confirm", fixed("/api/v1/admin/assign/confirm"))
	mux.Handle("POST /api/admin/assign/unconfirm", fixed("/api/v1/admin/assign/unconfirm"))
	mux.Handle("GET /api/admin/assign", fixed("/api/v1/admin/assign"))
	mux.Handle("GET /api/admin/assign/board", fixed("/api/v1/admin/assign/board"))
	mux.Handle("POST /api/admin/assign/assignments", fixed("/api/v1/admin/assign/assignments"))
	pair := func(suffix string) http.Handler {
		return rewriteFunc(apiH, func(r *http.Request) string {
			return "/api/v1/admin/assign/assignments/" + url.PathEscape(r.PathValue("userId")) + "/" + url.PathEscape(r.PathValue("slotId")) + suffix
		})
	}
	mux.Handle("DELETE /api/admin/assign/assignments/{userId}/{slotId}", pair(""))
	mux.Handle("PUT /api/admin/assign/assignments/{userId}/{slotId}/lock", pair("/lock"))
	// 利用者・有効化・操作履歴・初回確認（旧 Hono の admin の users・activation・audit と、/api/me）。ID は数字でなければ Go が 404 にする
	mux.Handle("GET /api/me", fixed("/api/v1/me/session"))
	mux.Handle("GET /api/me/onboarding", fixed("/api/v1/me/onboarding"))
	mux.Handle("POST /api/me/onboarding/confirm", fixed("/api/v1/me/onboarding/confirm"))
	mux.Handle("GET /api/admin/users", fixed("/api/v1/admin/users"))
	mux.Handle("POST /api/admin/users", fixed("/api/v1/admin/users"))
	mux.Handle("POST /api/admin/users/import", fixed("/api/v1/admin/users/import"))
	mux.Handle("PUT /api/admin/users/{id}", byID("/api/v1/admin/users/", ""))
	mux.Handle("DELETE /api/admin/users/{id}", byID("/api/v1/admin/users/", ""))
	mux.Handle("DELETE /api/admin/users/{id}/identity", byID("/api/v1/admin/users/", "/identity"))
	mux.Handle("GET /api/admin/activation", fixed("/api/v1/admin/activation"))
	mux.Handle("PUT /api/admin/activation", fixed("/api/v1/admin/activation"))
	mux.Handle("GET /api/admin/audit", fixed("/api/v1/admin/audit"))
	mux.Handle("POST /api/admin/slots", fixed("/api/v1/admin/slots"))
	// Go に回した API の中で、対応のない形（別の番号の型など）は、旧 Hono と同じ 404 の形で返す
	mux.Handle("/api/", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"not_found"}`))
	}))
}

// rewriteFunc は要求の元のパスを変えないまま、Go の API の URL（to が返す）に書き換えて処理する。
func rewriteFunc(next http.Handler, to func(*http.Request) string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := to(r)
		r2 := r.Clone(r.Context())
		u := *r.URL
		u.Path, u.RawPath = path, ""
		r2.URL = &u
		next.ServeHTTP(w, r2)
	})
}
