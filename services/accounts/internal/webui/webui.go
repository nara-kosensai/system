// Package webui は Kosensai ID の画面（サーバーが配る HTML と、その JavaScript・CSS）。
// 画面は /api/v1 を呼ぶだけで、ビルドの手順はない（ES モジュール・外部の CDN なし）。
// 中身は go:embed で実行ファイルに入る。CSP は httpx の既定（script-src は 'self'）に従い、
// インラインのスクリプト・イベント属性・style 属性は使わない。
package webui

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"strings"
)

//go:embed pages assets
var files embed.FS

// 資産の URL には内容のハッシュ（?v=）を付ける。Cloudflare などの前段のキャッシュが、古い版や
// 公開の前に返した 404 を持ち続けても、版が変われば別の URL になる。HTML の /ui/NAME と、
// JavaScript の './NAME' の import、CSS の url() の /ui/NAME（フォント）を、起動時に書き換える。
var (
	assetBody    = map[string][]byte{} // 書き換えた後の中身
	assetVersion = map[string]string{} // 中身のハッシュ
	assetRef     = regexp.MustCompile(`(/ui/|\./)([a-z0-9-]+\.(?:js|css|woff2|svg|png))`)
)

func init() {
	entries, err := fs.ReadDir(files, "assets")
	if err != nil {
		panic("webui: " + err.Error())
	}
	for _, e := range entries {
		b, err := fs.ReadFile(files, "assets/"+e.Name())
		if err != nil {
			panic("webui: " + err.Error())
		}
		assetBody[e.Name()] = b
	}
	// import のつながりの深さぶん繰り返すと、参照先の版が決まってから参照元の版が決まる
	for range 4 {
		for name, b := range assetBody {
			sum := sha256.Sum256(b)
			assetVersion[name] = hex.EncodeToString(sum[:8])
		}
		for name := range assetBody {
			raw, _ := fs.ReadFile(files, "assets/"+name)
			assetBody[name] = withVersions(raw)
		}
	}
}

// withVersions は /ui/NAME・'./NAME' に ?v=版 を付ける（JavaScript・CSS・フォント・アイコン）。
func withVersions(b []byte) []byte {
	return assetRef.ReplaceAllFunc(b, func(m []byte) []byte {
		sub := assetRef.FindSubmatch(m)
		v, ok := assetVersion[string(sub[2])]
		if !ok {
			return m
		}
		return append(append([]byte{}, m...), []byte("?v="+v)...)
	})
}

// pageFiles は画面の経路と、配る HTML（pages/ の中のファイル）。
var pageFiles = map[string]string{
	"/login":               "login.html",
	"/login/second-factor": "second-factor.html",
	"/consent":             "consent.html",
	"/logged-out":          "logged-out.html",
	"/saml/continue":       "saml-continue.html",
	"/settings":            "settings.html",
	"/settings/security":   "settings.html",
	"/admin/apps":          "admin.html",
	"/admin/saml":          "admin.html",
	"/admin/approvals":     "admin.html",
}

// samlPageCSP は /saml/continue だけの CSP。SAML の応答は SP の ACS へフォームで送るので、
// form-action に SP の https の origin が要る（SP は登録で決まり、ここでは一覧にできない）。
// 他の指令は httpx の既定と同じ。
const samlPageCSP = "default-src 'self'; img-src 'self' data:; style-src 'self'; object-src 'none'; " +
	"base-uri 'self'; frame-ancestors 'none'; form-action 'self' https:"

// Register は画面と資産の経路を mux に登録する（GET のみ）。
func Register(mux *http.ServeMux) {
	for route, file := range pageFiles {
		csp := ""
		if route == "/saml/continue" {
			csp = samlPageCSP
		}
		mux.Handle("GET "+route, page(file, csp))
	}
	mux.Handle("GET /ui/{file}", assets())
	// HTML の指定を見ずに /favicon.ico を取りに来るもの（ブックマークなど）へ、同じアイコンを返す
	mux.Handle("GET /favicon.ico", http.RedirectHandler("/ui/favicon-48.png", http.StatusFound))
	// トップ（https://accounts.nara-kosensai.com/）は設定の画面へ。ログインしていなければ、設定の画面がログインへ送る
	mux.Handle("GET /{$}", http.RedirectHandler("/settings", http.StatusFound))
}

// page は HTML を返す。画面は人ごとの内容なので、キャッシュさせない。
func page(file, csp string) http.Handler {
	body, err := fs.ReadFile(files, "pages/"+file)
	if err != nil {
		// 埋め込んだファイルが無いのは、ビルドの誤り（テストで見つかる）
		panic("webui: missing page " + file)
	}
	body = withVersions(body)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Cache-Control", "no-store")
		if csp != "" {
			h.Set("Content-Security-Policy", csp)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	})
}

// assets は /ui/ の JavaScript・CSS・フォント・アイコンを返す。内容のハッシュを ETag にして、変わったときだけ取り直させる
// （キャッシュはさせるが、再検証する。URL に版を入れないので、モジュールどうしの import も壊れない）。
func assets() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("file")
		ctype, ok := contentType(name)
		if !ok || path.Base(name) != name {
			http.NotFound(w, r)
			return
		}
		body, found := assetBody[name]
		if !found {
			http.NotFound(w, r)
			return
		}
		etag := `"` + assetVersion[name] + `"`
		h := w.Header()
		h.Set("ETag", etag)
		// 版の付いた URL は中身が変わらないので、長く持たせてよい。版の無い・古い版の URL は毎回確かめさせる
		if r.URL.Query().Get("v") == assetVersion[name] {
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			h.Set("Cache-Control", "no-cache")
		}
		if strings.Contains(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		h.Set("Content-Type", ctype)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body) // #nosec G705 -- 埋め込みの固定の資産（人の入力は含まない）
	})
}

// contentType は配ってよい資産の種類（JavaScript・CSS・フォント・アイコン）。HTML や他の拡張子は /ui/ から配らない。
func contentType(name string) (string, bool) {
	switch path.Ext(name) {
	case ".js":
		return "text/javascript; charset=utf-8", true
	case ".css":
		return "text/css; charset=utf-8", true
	case ".woff2":
		return "font/woff2", true
	case ".svg":
		return "image/svg+xml", true
	case ".png":
		return "image/png", true
	}
	return "", false
}
