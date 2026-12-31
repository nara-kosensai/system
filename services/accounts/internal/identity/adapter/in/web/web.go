// Package web は identity の HTTP 側（Cookie・セッションの読み込み・接続元の IP）。
package web

import (
	"context"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/accounts/internal/identity/app"
	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
	"github.com/fumikun/hr/services/accounts/internal/identity/port"
)

// Cookies はセッションとログイン前の状態の Cookie（03-FR-56）。
// https では __Host- を付け、Secure・Path=/・Domain なしにする（サブドメインから上書きできない）。
// http（開発）では、同じ localhost の KOS（hr_session）と名前が混ざらないよう kid_ の名前にする（ポートは Cookie を分けない）。
type Cookies struct{ Secure bool }

func (c Cookies) SessionName() string {
	if c.Secure {
		return "__Host-hr_session"
	}
	return "kid_session"
}

func (c Cookies) PreName() string {
	if c.Secure {
		return "__Host-hr_pre"
	}
	return "kid_pre"
}

func (c Cookies) cookie(name, value string, maxAge time.Duration) *http.Cookie {
	return &http.Cookie{ // #nosec G124 -- Secure は AUTH_URL が https のときだけ真。HttpOnly と SameSite は常に付ける（19-FR-20）
		Name: name, Value: value, Path: "/", HttpOnly: true, Secure: c.Secure,
		// Microsoft からの戻り（別サイトからのトップレベルの GET）で送られるよう Lax。CSRF は SameOrigin で防ぐ
		SameSite: http.SameSiteLaxMode, MaxAge: int(maxAge.Seconds()),
	}
}

// sessionCookie はセッションの Cookie。https では SameSite=None にして、FedCM（別サイトの RP からの要求。SPEC-07 07-FR-03）
// でも送られるようにする。None は Secure が要るので、http（開発）では Lax のまま。
// SameSite=None にすると、別サイトからの POST などにも Cookie が付く。その分の防ぎは、各経路の Sec-Fetch-Site の検査で行う（cross-site の検査）。
// #nosec G124 -- HttpOnly は c.cookie が付ける。Secure と SameSite=None は https のときだけ（http の開発では Lax）
func (c Cookies) sessionCookie(name, value string, maxAge time.Duration) *http.Cookie {
	ck := c.cookie(name, value, maxAge)
	if c.Secure {
		ck.SameSite = http.SameSiteNoneMode
	}
	return ck
}

// SetSession はセッションの Cookie を書く。
func (c Cookies) SetSession(w http.ResponseWriter, tok string) {
	http.SetCookie(w, c.sessionCookie(c.SessionName(), tok, domain.SessionMaxAge))
}

// ClearSession はセッションの Cookie を消す。
func (c Cookies) ClearSession(w http.ResponseWriter) {
	ck := c.sessionCookie(c.SessionName(), "", 0) // #nosec G124 -- 作るのは sessionCookie（Secure・HttpOnly を付ける）
	ck.MaxAge = -1
	http.SetCookie(w, ck)
}

// Session は要求のセッションの Cookie の値。
func (c Cookies) Session(r *http.Request) string {
	if ck, err := r.Cookie(c.SessionName()); err == nil {
		return ck.Value
	}
	return ""
}

// Pre はログイン前の状態の Cookie の値を返す。なければ作って書く。
func (c Cookies) Pre(w http.ResponseWriter, r *http.Request) string {
	if ck, err := r.Cookie(c.PreName()); err == nil && len(ck.Value) >= 40 {
		return ck.Value
	}
	tok, _ := app.NewToken()
	http.SetCookie(w, c.cookie(c.PreName(), tok, domain.PreSessionTTL))
	return tok
}

// SetPre は2つ目の要素を待つ状態の Cookie を書く（10分。05-FR-10）。
func (c Cookies) SetPre(w http.ResponseWriter, tok string) {
	http.SetCookie(w, c.cookie(c.PreName(), tok, domain.PreSessionTTL))
}

// ClearPre はログイン前の状態の Cookie を消す（ログインが済んだとき）。
func (c Cookies) ClearPre(w http.ResponseWriter) {
	ck := c.cookie(c.PreName(), "", 0) // #nosec G124 -- 作るのは上の cookie()（Secure・HttpOnly・SameSite を付ける）
	ck.MaxAge = -1
	http.SetCookie(w, ck)
}

// ExistingPre は既にあるログイン前の状態の Cookie の値（なければ空）。
func (c Cookies) ExistingPre(r *http.Request) string {
	if ck, err := r.Cookie(c.PreName()); err == nil {
		return ck.Value
	}
	return ""
}

type httpKey struct{}

type exchange struct {
	w http.ResponseWriter
	r *http.Request
}

// WithHTTP は ctx に応答と要求を入れる（生成した strict ハンドラから Cookie を読み書きするため）。
func WithHTTP(ctx context.Context, w http.ResponseWriter, r *http.Request) context.Context {
	return context.WithValue(ctx, httpKey{}, exchange{w, r})
}

// HTTPFrom は ctx の応答と要求を返す。
func HTTPFrom(ctx context.Context) (http.ResponseWriter, *http.Request) {
	e, _ := ctx.Value(httpKey{}).(exchange)
	return e.w, e.r
}

// ClientIP は接続元の IP。trust 段の前段のプロキシを信用し、X-Forwarded-For の右から trust 番目を使う。
func ClientIP(r *http.Request, trust int) string {
	if trust > 0 {
		var hops []string
		for _, v := range r.Header.Values("X-Forwarded-For") {
			for _, h := range strings.Split(v, ",") {
				if h = strings.TrimSpace(h); h != "" {
					hops = append(hops, h)
				}
			}
		}
		if i := len(hops) - trust; i >= 0 && i < len(hops) {
			if ip := net.ParseIP(hops[i]); ip != nil {
				return ip.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// Resolver はセッションの Cookie を読んで、ログイン中の人を ctx に入れる。
type Resolver interface {
	Resolve(ctx context.Context, tok string) (*port.Principal, error)
}

// ResolvesSession は、この経路でセッションの Cookie を読むか。/api/ と FedCM（/fedcm/。SPEC-07）だけ。
func ResolvesSession(path string) bool {
	return strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/fedcm/")
}

// Middleware は /api/ と /fedcm/ の要求でセッションを読み込む（静的ファイルでは DB を引かない）。
func Middleware(res Resolver, c Cookies, log interface {
	ErrorContext(ctx context.Context, msg string, args ...any)
}) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !ResolvesSession(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			tok := c.Session(r)
			if tok == "" {
				next.ServeHTTP(w, r)
				return
			}
			p, err := res.Resolve(r.Context(), tok)
			if err != nil {
				// DB の障害などは未ログイン扱いにせず 503（ログアウトしたように見せない）
				log.ErrorContext(r.Context(), "identity: resolve session", "err", err)
				http.Error(w, "service unavailable", http.StatusServiceUnavailable)
				return
			}
			if p == nil {
				c.ClearSession(w)
				next.ServeHTTP(w, r)
				return
			}
			ctx := port.WithPrincipal(r.Context(), p)
			ctx = tx.WithActor(ctx, tx.Actor{PersonID: p.PersonID, IsAdmin: p.IsAdmin})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
