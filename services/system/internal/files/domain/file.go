// Package domain は添付ファイルの規則（SPEC-11 11-FR-51・53）。
package domain

import (
	"archive/zip"
	"bytes"
	"errors"
	"strings"
	"time"
)

var (
	// ErrNotAllowed は、許可されていない種類のファイルのとき（11-FR-51）。
	ErrNotAllowed = errors.New("files: this file type is not allowed")
	// ErrMacro は、マクロ付きのファイルのとき（11-FR-51）。
	ErrMacro = errors.New("files: files with macros are not allowed")
	// ErrTooLarge は、上限を超えるとき。
	ErrTooLarge = errors.New("files: file is too large")
	// ErrNotFound は、ファイルがないか、見る権限がないとき。
	ErrNotFound = errors.New("files: not found")
	// ErrNotClean は、検査を通っていないファイルを配ろうとしたとき（11-FR-53）。
	ErrNotClean = errors.New("files: file has not passed scanning")
	// ErrEncryptionUnavailable は、要配慮の添付（暗号化）を扱う鍵がないとき（11-FR-55）。
	ErrEncryptionUnavailable = errors.New("files: sensitive files need an encryption key")
	// ErrPreviewNotReady は、PDF の見本がまだないか、作れなかったとき（11-FR-52）。
	ErrPreviewNotReady = errors.New("files: preview is not ready")
	// ErrThumbnailNotReady は、サムネイルがないとき（画像でない、作れなかった、など）。
	ErrThumbnailNotReady = errors.New("files: thumbnail is not ready")
	// ErrStorageUnavailable は、その行の保存先（R2）が設定されていないとき。
	ErrStorageUnavailable = errors.New("files: storage backend is not configured")
	// ErrUploadIncomplete は、署名付き URL での送信が終わっていない（中身がまだ R2 にない）とき（11-FR-50）。
	ErrUploadIncomplete = errors.New("files: the upload is not complete")
	// ErrSizeMismatch は、送られた中身の大きさが、予約したときの大きさと違うとき（11-FR-50）。
	ErrSizeMismatch = errors.New("files: the uploaded size does not match the reserved size")
	// ErrLinkInvalid は、配信の URL の署名が合わない・壊れているとき（11-FR-54）。
	ErrLinkInvalid = errors.New("files: download link is invalid")
	// ErrLinkExpired は、配信の URL の有効期限が切れたとき（11-FR-54）。
	ErrLinkExpired = errors.New("files: download link has expired")
)

// MaxSize は一つのファイルの上限（バイト。11-FR-50 の 20MB。音源は SPEC-14 で 50MB と決めるが、その目的はまだない）。
const MaxSize = 20 << 20

// PurgeAfterDelete は削除の印を付けてから、R2 の中身を消すまでの日数（19-NFR-21）。
const PurgeAfterDelete = 30 * 24 * time.Hour

// 状態（11-FR-53）。clean になるまで本人以外には見せない。
const (
	StatusPending  = "pending"
	StatusScanning = "scanning"
	StatusClean    = "clean"
	StatusRejected = "rejected"
)

// Detect は中身（マジックバイト）から種類を決め、許可されているかを確かめる（11-FR-51・52）。
// 対象は PDF・docx・xlsx・PNG・JPEG・WebP・HEIC。マクロ付き（docm・xlsm、docx や xlsx に入った vbaProject）は拒否。
func Detect(name string, data []byte) (string, error) {
	if len(data) > MaxSize {
		return "", ErrTooLarge
	}
	switch {
	case bytes.HasPrefix(data, []byte("%PDF-")):
		return "pdf", nil
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return "png", nil
	case bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}):
		return "jpeg", nil
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "webp", nil
	case len(data) >= 12 && string(data[4:8]) == "ftyp" && isHEIFBrand(string(data[8:12])):
		return "heic", nil
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		if hasMacro(data) {
			return "", ErrMacro
		}
		switch ext(name) {
		case "docx":
			return "docx", nil
		case "xlsx":
			return "xlsx", nil
		case "docm", "xlsm":
			return "", ErrMacro
		}
	}
	return "", ErrNotAllowed
}

func isHEIFBrand(b string) bool {
	switch b {
	case "heic", "heix", "heim", "heis", "mif1":
		return true
	}
	return false
}

// hasMacro は zip の中に VBA のマクロ（vbaProject.bin）があるかを返す。
func hasMacro(data []byte) bool {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return false
	}
	for _, f := range zr.File {
		if f.Name == "word/vbaProject.bin" || f.Name == "xl/vbaProject.bin" || f.Name == "vbaProject.bin" {
			return true
		}
	}
	return false
}

func ext(name string) string {
	for i := len(name) - 1; i >= 0; i-- {
		if name[i] == '.' {
			return strings.ToLower(name[i+1:])
		}
		if name[i] == '/' || name[i] == '\\' {
			break
		}
	}
	return ""
}
