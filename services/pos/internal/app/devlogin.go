package app

import (
	"context"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/tx"
	authhttp "github.com/fumikun/hr/libs/go/rp/auth/adapter/in/http"
	authapp "github.com/fumikun/hr/libs/go/rp/auth/app"
	"github.com/fumikun/hr/libs/go/rp/principal"
	"github.com/fumikun/hr/libs/go/rp/session"
	"github.com/fumikun/hr/libs/go/rp/sessions"
	"github.com/fumikun/hr/libs/go/rp/web"
)

// maxDevLoginBody は開発用ログインの本文（メールと戻り先）の上限
const maxDevLoginBody = 8 << 10

// devLogin はステージングのログイン（APP_ENV=staging のときだけ。条件は config が確かめる）。
// ログインの提供元（Microsoft・Kosensai ID）の代わりに、/login でテストアカウントを選ぶ画面を出す。パスワードは要らない。
// SPA の /login と本番のビルドには何も足さず、画面はここ（サーバー）で作る。
type devLogin struct {
	ident   *sessions.Service
	runner  *tx.PgxRunner
	clock   clock.Clock
	cookies web.Cookies
	trust   int
	log     *slog.Logger
}

// register はログイン・再認証・ログアウトの経路を登録する（RP の RegisterSignIn の代わり）。
// 再認証は、同じ画面で人を選び直すこと（新しいセッションの auth_time が今になる）。
func (d *devLogin) register(mux *http.ServeMux, sameOrigin func(http.Handler) http.Handler) {
	mux.HandleFunc("GET "+posLoginPage, d.page)
	mux.Handle("POST "+posLoginPage, sameOrigin(http.HandlerFunc(d.login)))
	toPage := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, posLoginPage+"?next="+url.QueryEscape(authapp.SafeNext(r.URL.Query().Get("next"))), http.StatusFound)
	}
	mux.HandleFunc("GET "+posLoginPath, toPage)
	mux.HandleFunc("GET "+authhttp.ReauthPath, toPage)
	mux.Handle("POST "+authhttp.LogoutPath, sameOrigin(http.HandlerFunc(d.logout)))
}

func (d *devLogin) meta(r *http.Request) principal.Meta {
	return principal.Meta{RequestID: httpx.RequestID(r.Context()), IP: web.ClientIP(r, d.trust), UserAgent: r.UserAgent()}
}

// devUser は選べる人。Shops は担当の店舗（店長か担当か）。
type devUser struct {
	Email, Name string
	IsAdmin     bool
	Shops       []string
}

// users は今ログインできる人（有効な人）の一覧。店舗の担当が先、次に管理者、そのあと名前の順。
func (d *devLogin) users(ctx context.Context) ([]devUser, error) {
	// ログインの前に読むので、行レベルセキュリティではシステムの仕事として読む
	ctx = tx.WithSystem(ctx)
	rows, err := d.runner.Querier(ctx).Query(ctx, `
WITH roles AS (
  SELECT sm.person_id, sm.shop_id, sm.role = 'manager' AS manager FROM pos_shop_member sm
  UNION ALL
  SELECT m.person_id, s.id, m.role = 'representative'
    FROM membership m JOIN pos_shop s ON s.participation_id = m.participation_id
   WHERE m.role IN ('representative', 'seller', 'cook', 'ingredient_manager')
), shops AS (
  SELECT r.person_id, s.name || CASE WHEN bool_or(r.manager) THEN ' 店長' ELSE ' 担当' END AS label
    FROM roles r JOIN pos_shop s ON s.id = r.shop_id GROUP BY r.person_id, s.id, s.name
)
SELECT p.email, p.display_name, p.is_admin,
       COALESCE((SELECT array_agg(label ORDER BY label) FROM shops WHERE person_id = p.id), ARRAY[]::text[]) AS labels
  FROM person p
 WHERE p.status = 'active'
   AND (p.is_admin OR p.activated_at <= $1
        OR EXISTS (SELECT 1 FROM user_roles r WHERE r.user_id = p.legacy_id AND r.kind = 'manager'))
 ORDER BY EXISTS (SELECT 1 FROM shops WHERE person_id = p.id) DESC, p.is_admin DESC, p.display_name, p.email`, d.clock.Now())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (devUser, error) {
		var u devUser
		err := row.Scan(&u.Email, &u.Name, &u.IsAdmin, &u.Shops)
		return u, err
	})
}

var devLoginPage = template.Must(template.New("dev-login").Funcs(template.FuncMap{"join": strings.Join}).Parse(`<!DOCTYPE html>
<html lang="ja"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><meta name="robots" content="noindex">
<title>ログイン（ステージング）</title>
<style>
:root{color-scheme:light dark}
body{font-family:system-ui,sans-serif;max-width:28rem;margin:0 auto;padding:1.5rem;line-height:1.6}
h1{font-size:1.25rem}
ul{list-style:none;margin:0;padding:0;display:grid;gap:.5rem}
button{font:inherit;width:100%;min-height:2.75rem;padding:.5rem .75rem;text-align:left;border:1px solid GrayText;border-radius:.5rem;background:Canvas;color:CanvasText;cursor:pointer}
button:hover{background:color-mix(in srgb,CanvasText 8%,Canvas)}
small{display:block;opacity:.75;overflow-wrap:anywhere}
</style></head>
<body><main>
<h1>模擬店のレジ・キッチン（ステージング）</h1>
<p>確認用の環境です。テストアカウントを選ぶと、パスワードなしでログインします。</p>
{{if .Error}}<p role="alert"><strong>{{.Error}}</strong></p>{{end}}
<form method="post" action="/login">
<input type="hidden" name="next" value="{{.Next}}">
<ul>{{range .Users}}
<li><button name="email" value="{{.Email}}">{{.Name}}{{if .IsAdmin}}（管理者）{{end}}<small>{{if .Shops}}{{join .Shops "・"}} — {{end}}{{.Email}}</small></button></li>{{else}}
<li>テストアカウントがありません。</li>{{end}}
</ul></form>
</main></body></html>`))

// page はテストアカウントを選ぶ画面。
func (d *devLogin) page(w http.ResponseWriter, r *http.Request) {
	d.render(w, r, r.URL.Query().Get("next"), "", http.StatusOK)
}

func (d *devLogin) render(w http.ResponseWriter, r *http.Request, next, msg string, status int) {
	us, err := d.users(r.Context())
	if err != nil {
		d.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := devLoginPage.Execute(w, map[string]any{"Users": us, "Next": authapp.SafeNext(next), "Error": msg}); err != nil {
		d.log.WarnContext(r.Context(), "pos: dev login page", "err", err)
	}
}

func (d *devLogin) fail(w http.ResponseWriter, r *http.Request, err error) {
	d.log.ErrorContext(r.Context(), "pos: dev login", "err", err)
	httpx.WriteProblem(w, r, http.StatusInternalServerError, "internal", "something went wrong on the server", "")
}

// login は選んだ人のセッションを作る。前の人のセッションは終える。
func (d *devLogin) login(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxDevLoginBody)
	if err := r.ParseForm(); err != nil {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid-request", "the form is invalid", "")
		return
	}
	ctx, m, next := r.Context(), d.meta(r), r.PostForm.Get("next")
	var id uuid.UUID
	sys := tx.WithSystem(ctx)
	err := d.runner.Querier(sys).QueryRow(sys, `SELECT id FROM person WHERE lower(email) = lower($1)`,
		strings.TrimSpace(r.PostForm.Get("email"))).Scan(&id)
	var tok string
	if errors.Is(err, pgx.ErrNoRows) {
		err = session.ErrLoginFailed
	}
	if err == nil {
		// 再認証の要る操作（21-FR-92）も試せるように、パスキーでログインした形にする。dev の印で開発用だと分かる
		l := principal.RPLogin{SID: "dev-" + uuid.NewString(), ACR: string(session.AAL2), AMR: []string{string(session.FactorDev), session.FactorPasskey.AMR()}}
		tok, _, err = d.ident.StartOIDCSessionIn(ctx, session.RealmPOS, id, l, d.clock.Now().Truncate(time.Second), m)
	}
	if errors.Is(err, session.ErrLoginFailed) {
		d.render(w, r, next, "このアカウントではログインできません。別のアカウントを選んでください。", http.StatusForbidden)
		return
	}
	if err != nil {
		d.fail(w, r, err)
		return
	}
	if p := principal.PrincipalFrom(ctx); p != nil {
		if err := d.ident.Logout(ctx, p, m); err != nil {
			d.log.WarnContext(ctx, "pos: dev login: end the previous session", "err", err)
		}
	}
	d.cookies.SetSession(w, tok)
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, authapp.SafeNext(next), http.StatusSeeOther) // #nosec G710 -- SafeNext を通した同じオリジンのパス
}

// logout はセッションを終えて、選ぶ画面に戻す。
func (d *devLogin) logout(w http.ResponseWriter, r *http.Request) {
	d.cookies.ClearSession(w)
	w.Header().Set("Cache-Control", "no-store")
	if p := principal.PrincipalFrom(r.Context()); p != nil {
		if err := d.ident.Logout(r.Context(), p, d.meta(r)); err != nil {
			d.fail(w, r, err)
			return
		}
	}
	http.Redirect(w, r, posLoginPage, http.StatusSeeOther)
}
