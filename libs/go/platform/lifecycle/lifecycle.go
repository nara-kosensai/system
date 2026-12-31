// Package lifecycle はグレースフルシャットダウンを扱う（01-FR-16）。
package lifecycle

import (
	"net/http"
	"sync/atomic"

	"github.com/fumikun/hr/libs/go/platform/httpx"
)

// Drain は停止の開始を覚え、以降の新しい要求を 503 にする。
type Drain struct{ draining atomic.Bool }

// Start は停止を始める。
func (d *Drain) Start() { d.draining.Store(true) }

// Draining は停止中かを返す。
func (d *Drain) Draining() bool { return d.draining.Load() }

// Middleware は停止中の新しい要求を 503 にする（keep-alive の接続で来る要求も含む）。
func (d *Drain) Middleware() httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if d.Draining() {
				w.Header().Set("Connection", "close")
				w.Header().Set("Retry-After", "5")
				httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "shutting-down", "the server is restarting; please wait a moment and try again", "")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
