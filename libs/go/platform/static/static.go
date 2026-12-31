// Package static はビルド済みの SPA（web/dist）を配る（SPEC-02 §6 の段1b）。
//
//   - ビルド時に作った .zst・.gz の変種（web/scripts/precompress.mjs）を Accept-Encoding で選んで返す。要求ごとには圧縮しない。
//   - 変種ごとに ETag を分ける（SPEC-01 §7）。ETag は中身のハッシュ。
//   - /assets/* はファイル名にハッシュが付くので1年の immutable、それ以外は no-cache（Hono の site.ts と同じ）。
//   - 未知のパスは index.html（SPA のルーティング）。ただし /assets/ と /api/ の未知のパスは 404。
//   - index.html は起動時に __SITE_URL__ を AUTH_URL のオリジンに置き換え、その場で圧縮して持つ。
package static

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/fumikun/hr/libs/go/platform/httpx"
)

// encodings は変種の拡張子。
// manualPrefix は利用マニュアルの URL の先頭。
const manualPrefix = "/manual"

var encodings = map[string]string{"zstd": ".zst", "gzip": ".gz"}

// 拡張子から Content-Type を決める。distroless には /etc/mime.types がないので、Go の組み込みにないものを足す。
var extraTypes = map[string]string{
	".webmanifest": "application/manifest+json",
	".woff2":       "font/woff2",
	".woff":        "font/woff",
	".ico":         "image/x-icon",
	".txt":         "text/plain; charset=utf-8",
	".map":         "application/json",
	".pdf":         "application/pdf",
}

type variant struct {
	file string // 空なら data を返す
	data []byte
	etag string
}

type asset struct {
	ctype    string
	modTime  time.Time
	variants map[string]variant // キーは "" | "zstd" | "gzip"
}

// Site は dist の中身（起動時に読んだもの）。
type Site struct {
	files map[string]*asset // キーは "/assets/x.js" の形
	index *asset
}

// Options は配信の設定。
type Options struct {
	Dir string
	// SiteURL は index.html の __SITE_URL__ を置き換えるオリジン（OGP の絶対 URL）。空なら置き換えない
	SiteURL string
}

// Load は dist を読み、配信の準備をする。index.html がなければエラー。
func Load(o Options) (*Site, error) {
	s := &Site{files: map[string]*asset{}}
	root, err := filepath.Abs(o.Dir)
	if err != nil {
		return nil, err
	}
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		ext := filepath.Ext(p)
		if ext == ".zst" || ext == ".gz" {
			return nil // 変種は元のファイルと一緒に読む
		}
		rel, _ := filepath.Rel(root, p)
		urlPath := "/" + filepath.ToSlash(rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		a := &asset{ctype: contentType(p), modTime: info.ModTime(), variants: map[string]variant{}}
		if urlPath == "/index.html" {
			return nil // 後で別に読む
		}
		if a.variants[""], err = fileVariant(p, ""); err != nil {
			return err
		}
		for enc, suffix := range encodings {
			if _, err := os.Stat(p + suffix); err == nil {
				if a.variants[enc], err = fileVariant(p+suffix, enc); err != nil {
					return err
				}
			}
		}
		s.files[urlPath] = a
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("static: cannot read %s: %w", o.Dir, err)
	}
	html, err := os.ReadFile(filepath.Join(root, "index.html")) // #nosec G304 -- STATIC_DIR（運用者が決める）の index.html
	if err != nil {
		return nil, fmt.Errorf("static: index.html is missing (build web first): %w", err)
	}
	if o.SiteURL != "" {
		html = bytes.ReplaceAll(html, []byte("__SITE_URL__"), []byte(o.SiteURL))
	}
	if s.index, err = memoryAsset(html, "text/html; charset=utf-8"); err != nil {
		return nil, err
	}
	return s, nil
}

func contentType(p string) string {
	ext := strings.ToLower(filepath.Ext(p))
	if t, ok := extraTypes[ext]; ok {
		return t
	}
	if t := mime.TypeByExtension(ext); t != "" {
		return t
	}
	return "application/octet-stream"
}

func fileVariant(p, enc string) (variant, error) {
	f, err := os.Open(p) // #nosec G304 -- 配る先は STATIC_DIR（運用者が決める）の中のファイル
	if err != nil {
		return variant{}, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return variant{}, err
	}
	return variant{file: p, etag: etagOf(h.Sum(nil), enc)}, nil
}

func etagOf(sum []byte, enc string) string {
	tag := base64.RawURLEncoding.EncodeToString(sum[:12])
	if enc != "" {
		tag += "-" + strings.TrimPrefix(encodings[enc], ".")
	}
	return `"` + tag + `"`
}

// memoryAsset は中身から、圧縮した変種を作って持つ（index.html 用）。
func memoryAsset(b []byte, ctype string) (*asset, error) {
	sum := sha256.Sum256(b)
	a := &asset{ctype: ctype, modTime: time.Now().Truncate(time.Second), variants: map[string]variant{
		"": {data: b, etag: etagOf(sum[:], "")},
	}}
	if len(b) < httpx.MinCompressSize {
		return a, nil
	}
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedBestCompression), zstd.WithWindowSize(1<<23))
	if err != nil {
		return nil, err
	}
	zb := enc.EncodeAll(b, nil)
	_ = enc.Close()
	var gb bytes.Buffer
	gz, _ := gzip.NewWriterLevel(&gb, gzip.BestCompression)
	_, _ = gz.Write(b)
	if err := gz.Close(); err != nil {
		return nil, err
	}
	a.variants["zstd"] = variant{data: zb, etag: etagOf(sum[:], "zstd")}
	a.variants["gzip"] = variant{data: gb.Bytes(), etag: etagOf(sum[:], "gzip")}
	return a, nil
}

// ServeHTTP は GET・HEAD で dist の中身を返す。
func (s *Site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		httpx.WriteProblem(w, r, http.StatusMethodNotAllowed, "method-not-allowed", "this operation is not allowed", "")
		return
	}
	p := path.Clean("/" + r.URL.Path)
	switch {
	case p == "/" || p == "/index.html":
		s.serve(w, r, s.index, p)
		return
	case p == "/.well-known/microsoft-identity-association":
		// Entra ID のパブリッシャードメイン検証は拡張子なしの URL も取りに来る（Hono と同じ）
		p += ".json"
	}
	if a, ok := s.files[p]; ok {
		s.serve(w, r, a, p)
		return
	}
	// 利用マニュアル（VitePress。docs/manual）は /manual/ の下に置く。ディレクトリは index.html を返し、
	// 無いパスは SPA の画面に落とさず 404 にする
	if p == manualPrefix || strings.HasPrefix(p, manualPrefix+"/") {
		if a, ok := s.files[p+"/index.html"]; ok {
			s.serve(w, r, a, p+"/index.html")
			return
		}
		httpx.WriteProblem(w, r, http.StatusNotFound, "not-found", "not found", "")
		return
	}
	if strings.HasPrefix(p, "/assets/") || strings.HasPrefix(p, "/api/") || p == "/api" || strings.HasPrefix(p, "/.well-known/") {
		httpx.WriteProblem(w, r, http.StatusNotFound, "not-found", "not found", "")
		return
	}
	s.serve(w, r, s.index, "/index.html")
}

func (s *Site) serve(w http.ResponseWriter, r *http.Request, a *asset, p string) {
	h := w.Header()
	enc := ""
	if len(a.variants) > 1 {
		if !slices.Contains(h.Values("Vary"), "Accept-Encoding") {
			h.Add("Vary", "Accept-Encoding")
		}
		enc = httpx.NegotiateEncoding(r, func(e string) bool { _, ok := a.variants[e]; return ok })
	}
	v := a.variants[enc]
	h.Set("Content-Type", a.ctype)
	h.Set("ETag", v.etag)
	if enc != "" {
		h.Set("Content-Encoding", enc)
	}
	if strings.HasPrefix(p, "/assets/") || strings.HasPrefix(p, manualPrefix+"/assets/") {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	if v.file == "" {
		http.ServeContent(w, r, "", a.modTime, bytes.NewReader(v.data))
		return
	}
	f, err := os.Open(v.file)
	if err != nil {
		h.Del("Content-Encoding")
		h.Del("ETag")
		h.Del("Cache-Control")
		if errors.Is(err, fs.ErrNotExist) {
			httpx.WriteProblem(w, r, http.StatusNotFound, "not-found", "not found", "")
			return
		}
		httpx.WriteProblem(w, r, http.StatusInternalServerError, "internal", "something went wrong on the server", "")
		return
	}
	defer f.Close()
	http.ServeContent(w, r, "", a.modTime, f)
}
