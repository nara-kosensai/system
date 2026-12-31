package app

import (
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fumikun/hr/libs/go/platform/httpx"
	filesapp "github.com/fumikun/hr/services/system/internal/files/app"
)

// 応答ヘッダー（11-FR-54）: 日本語の名前、PDF の inline と sandbox、常に nosniff と no-store。
func TestRawFileHeaders(t *testing.T) {
	pdf := filesapp.File{Name: "誓約書 (最終).pdf", Kind: "pdf"}
	h := http.Header{}
	setRawFileHeaders(h, pdf, true)
	if got := h.Get("Content-Type"); got != "application/pdf" {
		t.Errorf("Content-Type: %q", got)
	}
	cd := h.Get("Content-Disposition")
	if !strings.HasPrefix(cd, "inline; ") || h.Get("Content-Security-Policy") != "sandbox" {
		t.Errorf("PDF の inline: %q / CSP %q", cd, h.Get("Content-Security-Policy"))
	}
	if !strings.Contains(cd, `filename="___ (__).pdf"`) {
		t.Errorf("ASCII の名前: %q", cd)
	}
	if !strings.Contains(cd, "filename*=UTF-8''%E8%AA%93%E7%B4%84%E6%9B%B8%20%28%E6%9C%80%E7%B5%82%29.pdf") {
		t.Errorf("filename*: %q", cd)
	}
	if _, params, err := mime.ParseMediaType(cd); err != nil || params["filename"] != "誓約書 (最終).pdf" {
		t.Errorf("Content-Disposition が解析できない: %v %v", params, err)
	}
	if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Cache-Control") != "private, no-store" {
		t.Errorf("常につける応答ヘッダー: %v", h)
	}

	// PDF でなければ inline にしない。CSP もつけない
	img := filesapp.File{Name: "写真.png", Kind: "png"}
	h = http.Header{}
	setRawFileHeaders(h, img, true)
	if !strings.HasPrefix(h.Get("Content-Disposition"), "attachment; ") || h.Get("Content-Security-Policy") != "" {
		t.Errorf("PDF 以外の inline: %v", h)
	}
	if h.Get("Content-Type") != "image/png" {
		t.Errorf("画像の Content-Type: %q", h.Get("Content-Type"))
	}

	// 知らない種類は octet-stream
	h = http.Header{}
	setRawFileHeaders(h, filesapp.File{Name: "x", Kind: "other"}, false)
	if h.Get("Content-Type") != "application/octet-stream" {
		t.Errorf("既定の Content-Type: %q", h.Get("Content-Type"))
	}
}

// ファイル名の改行と引用符は ASCII の名前から外す（ヘッダーの注入を防ぐ）。
func TestContentDispositionStripsControls(t *testing.T) {
	cd := httpx.ContentDisposition("attachment", "a\r\nb\"c\\d.pdf")
	if strings.ContainsAny(cd, "\r\n") || !strings.Contains(cd, `filename="a__b_c_d.pdf"`) {
		t.Errorf("制御文字や引用符が残った: %q", cd)
	}
	if httpx.ContentDisposition("attachment", "") != `attachment; filename="file"; filename*=UTF-8''` {
		t.Errorf("空の名前: %q", httpx.ContentDisposition("attachment", ""))
	}
}

// 応答は中身をそのまま書き、ヘッダーを先に出す。
func TestRawFileResponseVisit(t *testing.T) {
	rec := httptest.NewRecorder()
	resp := rawFileResponse{file: filesapp.File{Name: "a.pdf", Kind: "pdf"}, data: []byte("%PDF-1.4"), inline: true}
	if err := resp.VisitDownloadFileRawResponse(rec); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || rec.Body.String() != "%PDF-1.4" || rec.Header().Get("Content-Length") != "8" {
		t.Fatalf("応答: %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
	if !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "inline; ") {
		t.Errorf("Content-Disposition: %q", rec.Header().Get("Content-Disposition"))
	}
}
