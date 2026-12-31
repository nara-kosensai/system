package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/wire"

	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/ratelimit"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/libs/go/rp/web"
	idport "github.com/fumikun/hr/services/system/internal/identity/port"
)

// RateLimitSet は、レート制限の Provider。
var RateLimitSet = wire.NewSet(ProvideRateLimiter)

// ProvideRateLimiter はレート制限の判定器を組み立てる（SPEC-19 19-FR-30）。
func ProvideRateLimiter(r *tx.PgxRunner, c clock.Clock) *ratelimit.Limiter {
	return &ratelimit.Limiter{R: r, Now: c.Now}
}

// 上限の既定（SPEC-19 3-4 の表）。
var (
	ruleLogin      = ratelimit.Rule{Name: "login", Limit: 10, Window: time.Minute}
	ruleOTPAddress = ratelimit.Rule{Name: "email-otp-address", Limit: 3, Window: 10 * time.Minute}
	ruleOTPIPDay   = ratelimit.Rule{Name: "email-otp-ip-day", Limit: 10, Window: 24 * time.Hour}
	ruleOTPVerify  = ratelimit.Rule{Name: "email-otp-verify", Limit: 5, Window: 5 * time.Minute}
	ruleTOTPVerify = ratelimit.Rule{Name: "totp-verify", Limit: 5, Window: 5 * time.Minute}
	ruleJoin       = ratelimit.Rule{Name: "join", Limit: 30, Window: time.Minute}
	// 招待コードは短いので、総当たりさせない（10-FR-77）
	ruleRedeem     = ratelimit.Rule{Name: "invite-code", Limit: 10, Window: 10 * time.Minute}
	ruleGeneralAPI = ratelimit.Rule{Name: "api", Limit: 600, Window: time.Minute}
	ruleUpload     = ratelimit.Rule{Name: "upload", Limit: 60, Window: time.Hour}
	rateBodyLimit  = 8 << 10 // メールの宛先を読むための本文の上限（これより大きい要求は、宛先のキーなしで数える）
)

// rateCheck は一つの要求に当てはまる上限と、そのキー。
type rateCheck struct {
	rule ratelimit.Rule
	key  string
}

// rateChecks は要求の (メソッド・パス) から、当てはまる上限を決める。
// メールの宛先で数えるものは、本文を読んで宛先を取り出し、要求の本文は元に戻す。
func rateChecks(r *http.Request, ip string) []rateCheck {
	p := r.URL.Path
	post := r.Method == http.MethodPost
	var out []rateCheck
	switch {
	case post && (p == "/api/v1/auth/passkey/options" || p == "/api/v1/auth/passkey/verify"):
		out = append(out, rateCheck{ruleLogin, "ip:" + ip})
	case post && p == "/api/v1/auth/email-otp":
		out = append(out, rateCheck{ruleOTPIPDay, "ip:" + ip})
		if addr := peekEmail(r); addr != "" {
			out = append(out, rateCheck{ruleOTPAddress, "email:" + addr})
		}
	case post && p == "/api/v1/auth/email-otp/verify":
		if addr := peekEmail(r); addr != "" {
			out = append(out, rateCheck{ruleOTPVerify, "email:" + addr})
		} else {
			out = append(out, rateCheck{ruleOTPVerify, "ip:" + ip})
		}
	case post && p == "/api/v1/auth/second-factor/totp":
		out = append(out, rateCheck{ruleTOTPVerify, "ip:" + ip})
	case post && p == "/api/v1/files":
		out = append(out, rateCheck{ruleUpload, personOrIP(r, ip)})
	case post && p == "/api/v1/me/invite-code":
		out = append(out, rateCheck{ruleRedeem, personOrIP(r, ip)})
	case strings.HasPrefix(p, "/api/v1/join/"):
		// 招待コードの確認は公開（コードを総当たりさせない。IP ごと）
		out = append(out, rateCheck{ruleJoin, "ip:" + ip})
	}
	// 一般の API は、ログインした人ごと（ログインしていなければ IP ごと）
	return append(out, rateCheck{ruleGeneralAPI, personOrIP(r, ip)})
}

// personOrIP は、ログインした人ならその人、そうでなければ IP のキー。
func personOrIP(r *http.Request, ip string) string {
	if by := idport.PrincipalFrom(r.Context()); by != nil {
		return "person:" + by.PersonID.String()
	}
	return "ip:" + ip
}

// peekEmail は、要求の本文から宛先（email）を読む。本文は読めるように戻す。
func peekEmail(r *http.Request) string {
	if r.Body == nil {
		return ""
	}
	head, err := io.ReadAll(io.LimitReader(r.Body, int64(rateBodyLimit)))
	rest := r.Body
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(head), rest), rest}
	if err != nil {
		return ""
	}
	var body struct {
		Email string `json:"email"`
	}
	if json.Unmarshal(head, &body) != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(body.Email))
}

// RateLimit は上限を超えた要求に 429（problem+json の rate-limited・Retry-After）を返す。
// 判定の記録が失敗したときは、要求を止めずにログに残す（DB が落ちている間の全停止を避ける）。
// 主体（ログインした人）を使うため、セッションの後に置く。
func RateLimit(l *ratelimit.Limiter, log *slog.Logger, trust int) httpx.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, "/api/v1/") {
				next.ServeHTTP(w, r)
				return
			}
			ip := web.ClientIP(r, trust)
			for _, c := range rateChecks(r, ip) {
				d, err := l.Allow(r.Context(), c.rule, c.key)
				if err != nil {
					if r.Context().Err() == nil {
						log.ErrorContext(r.Context(), "ratelimit: 記録できませんでした（要求は通します）", "rule", c.rule.Name, "err", err)
					}
					continue
				}
				if !d.Allowed {
					w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(d.RetryAfter.Seconds()))))
					httpx.WriteProblem(w, r, http.StatusTooManyRequests, "rate-limited", "please wait a moment and try again", "")
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// rateCleanup は古い記録を消す。ウィンドウの最長（1日）より長く残す。
func rateCleanup(ctx context.Context, l *ratelimit.Limiter, log *slog.Logger) {
	if _, err := l.Cleanup(ctx, 25*time.Hour); err != nil && ctx.Err() == nil {
		log.WarnContext(ctx, "ratelimit: cleanup", "err", err)
	}
}

// rateTrust は前段のプロキシの段数（config から）。
func rateTrust(cfg *config.Config) int { return cfg.TrustProxy }
