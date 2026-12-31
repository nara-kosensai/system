// Package pdf は Gotenberg（Chromium と LibreOffice の変換サービス）で PDF を作る（SPEC-13 13-FR-25）。
package pdf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ErrUnavailable は PDF のサービスが設定されていないとき（GOTENBERG_URL が空）
var ErrUnavailable = errors.New("pdf: the PDF service is not configured")

const (
	// requestTimeout は一回の変換の上限
	requestTimeout = 60 * time.Second
	// maxResponse は変換結果の大きさの上限（50MB）
	maxResponse = 50 << 20
)

// Client は Gotenberg の HTTP クライアント。BaseURL が空（または Client が nil）なら ErrUnavailable を返す。
type Client struct {
	BaseURL string // 例: http://gotenberg.hr.svc.cluster.local:3000
	HTTP    *http.Client
}

// Options は HTML から PDF を作る用紙の設定。0 の項目は既定値（A4 縦、余白 0.4 インチ）になる。
type Options struct {
	Landscape   bool
	PaperWidth  float64 // インチ。既定 8.27（A4）
	PaperHeight float64 // インチ。既定 11.7（A4）
	Margin      float64 // インチ。上下左右に同じ幅。既定 0.4
}

// HTMLToPDF は HTML を Chromium で PDF にする。
func (c *Client) HTMLToPDF(ctx context.Context, html []byte, opt Options) ([]byte, error) {
	if c == nil || c.BaseURL == "" {
		return nil, ErrUnavailable
	}
	if opt.PaperWidth == 0 {
		opt.PaperWidth = 8.27
	}
	if opt.PaperHeight == 0 {
		opt.PaperHeight = 11.7
	}
	if opt.Margin == 0 {
		opt.Margin = 0.4
	}
	fields := map[string]string{
		"paperWidth":      f2s(opt.PaperWidth),
		"paperHeight":     f2s(opt.PaperHeight),
		"marginTop":       f2s(opt.Margin),
		"marginBottom":    f2s(opt.Margin),
		"marginLeft":      f2s(opt.Margin),
		"marginRight":     f2s(opt.Margin),
		"landscape":       strconv.FormatBool(opt.Landscape),
		"printBackground": "true",
	}
	return c.post(ctx, "/forms/chromium/convert/html", "index.html", html, fields)
}

// OfficeToPDF は Office の文書（Word・Excel など）を LibreOffice で PDF にする。
func (c *Client) OfficeToPDF(ctx context.Context, filename string, data []byte) ([]byte, error) {
	if c == nil || c.BaseURL == "" {
		return nil, ErrUnavailable
	}
	return c.post(ctx, "/forms/libreoffice/convert", filename, data, nil)
}

// File は結合する PDF の一つ（順番どおりに並べる）
type File struct {
	Name string
	Data []byte
}

// Merge は PDF を順番どおりに一つにまとめる（Gotenberg の結合）。BaseURL が空（または Client が nil）なら ErrUnavailable。
func (c *Client) Merge(ctx context.Context, files []File) ([]byte, error) {
	if c == nil || c.BaseURL == "" {
		return nil, ErrUnavailable
	}
	if len(files) == 0 {
		return nil, errors.New("pdf: nothing to merge")
	}
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for _, f := range files {
		fw, err := mw.CreateFormFile("files", f.Name)
		if err != nil {
			return nil, err
		}
		if _, err := fw.Write(f.Data); err != nil {
			return nil, err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+"/forms/pdfengines/merge", &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("pdf: the PDF service request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("pdf: the PDF service returned status %d", resp.StatusCode)
	}
	out, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return nil, fmt.Errorf("pdf: reading the PDF service response: %w", err)
	}
	if len(out) > maxResponse {
		return nil, errors.New("pdf: the PDF is larger than 50MB")
	}
	return out, nil
}

// post は files に一つの中身を載せて変換の窓口へ送り、結果の PDF を返す。
func (c *Client) post(ctx context.Context, path, filename string, data []byte, fields map[string]string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			return nil, err
		}
	}
	fw, err := mw.CreateFormFile("files", filename)
	if err != nil {
		return nil, err
	}
	if _, err := fw.Write(data); err != nil {
		return nil, err
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+path, &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("pdf: the PDF service request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// 応答の中身は書かない（中身に利用者の入力が入ることがある）
		return nil, fmt.Errorf("pdf: the PDF service returned status %d", resp.StatusCode)
	}
	out, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return nil, fmt.Errorf("pdf: reading the PDF service response: %w", err)
	}
	if len(out) > maxResponse {
		return nil, errors.New("pdf: the PDF is larger than 50MB")
	}
	return out, nil
}

func f2s(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
