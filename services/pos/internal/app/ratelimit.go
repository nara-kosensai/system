package app

import (
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/ratelimit"
	"github.com/fumikun/hr/libs/go/rp/principal"
	"github.com/fumikun/hr/libs/go/rp/web"
)

// ruleGeneralAPI は一般の API の上限（SPEC-19 3-4 の表。KOS と同じ値で、記録の表も共用なので合わせて数える）。
// モバイルの注文・端末の登録の細かい上限は、pos モジュールが持つ。
var ruleGeneralAPI = ratelimit.Rule{Name: "api", Limit: 600, Window: time.Minute}

// RateLimit は上限を超えた要求に 429（problem+json の rate-limited・Retry-After）を返す。
// ログインした人ごと、ログインしていなければ IP ごとに数えるので、セッションの後に置く。
// 判定の記録が失敗したときは、要求を止めずにログに残す（DB が落ちている間の全停止を避ける）。
func RateLimit(l *ratelimit.Limiter, log *slog.Logger, trust int) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, "/api/v1/") {
				next.ServeHTTP(w, r)
				return
			}
			key := "ip:" + web.ClientIP(r, trust)
			if p := principal.PrincipalFrom(r.Context()); p != nil {
				key = "person:" + p.PersonID.String()
			}
			d, err := l.Allow(r.Context(), ruleGeneralAPI, key)
			if err != nil {
				if r.Context().Err() == nil {
					log.ErrorContext(r.Context(), "ratelimit: 記録できませんでした（要求は通します）", "rule", ruleGeneralAPI.Name, "err", err)
				}
			} else if !d.Allowed {
				w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(d.RetryAfter.Seconds()))))
				httpx.WriteProblem(w, r, http.StatusTooManyRequests, "rate-limited", "please wait a moment and try again", "")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
