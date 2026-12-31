package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/google/wire"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/crypto"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/libs/go/platform/pdf"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/services/system/internal/api"
	subapp "github.com/fumikun/hr/services/system/internal/documents/submission/app"
	"github.com/fumikun/hr/services/system/internal/files/adapter/out/pg"
	"github.com/fumikun/hr/services/system/internal/files/adapter/out/r2"
	filesapp "github.com/fumikun/hr/services/system/internal/files/app"
	filesdomain "github.com/fumikun/hr/services/system/internal/files/domain"
	"github.com/fumikun/hr/services/system/internal/identity/port"
	materialspg "github.com/fumikun/hr/services/system/internal/materials/adapter/out/pg"
	notifypg "github.com/fumikun/hr/services/system/internal/notify/adapter/out/pg"
)

// FilesSet は添付ファイル（SPEC-11）の Provider。
var FilesSet = wire.NewSet(
	ProvideObjectStore,
	ProvideDelivery,
	ProvideFiles,
	ProvideFilesHost,
	wire.Struct(new(FilesHandler), "*"),
)

// ProvideObjectStore は R2 の adapter を作る。R2_* が揃っていなければ nil（添付は DB に置く）。
func ProvideObjectStore(cfg *config.Config) *r2.Store {
	if !cfg.R2Enabled() {
		return nil
	}
	return r2.New(r2.Config{Endpoint: cfg.R2Endpoint, Bucket: cfg.R2Bucket, AccessKeyID: cfg.R2AccessKeyID, SecretAccessKey: cfg.R2SecretAccessKey})
}

// ProvideDelivery は配信の URL の発行を作る（FILES_PUBLIC_ORIGIN があるときだけ。鍵は FILES_URL_KEY）。なければ nil。
func ProvideDelivery(cfg *config.Config, c clock.Clock) *filesapp.Delivery {
	if !cfg.FilesEnabled() {
		return nil
	}
	return filesapp.NewDelivery(cfg.FilesPublicOrigin, cfg.FilesURLKey, c.Now)
}

// ProvideFiles は添付ファイルのユースケースを組み立てる。中身は R2（R2_* があるとき）か DB、検査は stub。
// 添付先の閲覧は提出の判断に任せる（11-FR-53）。要配慮の添付は鍵束で封じ（11-FR-55）、docx・xlsx の見本は PDF の変換に作らせる（11-FR-52）。
func ProvideFiles(r *tx.PgxRunner, c clock.Clock, sub *subapp.Service, env crypto.Envelope, pdfc *pdf.Client, objects *r2.Store, dlv *filesapp.Delivery) *filesapp.Service {
	st := pg.NewStore(r)
	svc := &filesapp.Service{Store: st, Blobs: st, Scanner: filesapp.PassScanner{},
		Attachments: fileAttachments{subs: submissionAttachments{svc: sub}, notes: notifypg.NewAnnounceStore(r), materials: materialspg.NewStore(r)},
		Sealer:      env, Office: pdfc, Delivery: dlv, Now: c.Now}
	if objects != nil {
		svc.Objects, svc.Presigner = objects, objects
	}
	return svc
}

// filesPreviewWorker は見本の待ちを一件ずつ作り続ける（サーバーの内部のループ）。待ちがなくなったら interval ごとに見る。
func filesPreviewWorker(svc *filesapp.Service, log *slog.Logger, interval time.Duration) func(context.Context) {
	return func(ctx context.Context) {
		for {
			did, err := svc.WorkPreview(ctx)
			if err != nil && ctx.Err() == nil {
				log.ErrorContext(ctx, "files: preview", "err", err)
			}
			if did {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(interval):
			}
		}
	}
}

// fileAttachments は、人が添付を読めるかを、添付先の提出・お知らせ・資料のどれかで決める（files の Attachments port の実装）。
// どれかで読めれば読める（11-FR-53・12-FR-36・25-FR-07）。
type fileAttachments struct {
	subs      submissionAttachments
	notes     *notifypg.AnnounceStore
	materials *materialspg.Store
}

func (a fileAttachments) CanRead(ctx context.Context, viewer uuid.UUID, isAdmin bool, fileID uuid.UUID) (bool, error) {
	ok, err := a.subs.CanRead(ctx, viewer, isAdmin, fileID)
	if err != nil || ok {
		return ok, err
	}
	if ok, err = a.notes.CanReadFile(ctx, viewer, fileID); err != nil || ok {
		return ok, err
	}
	return a.materials.CanReadFile(ctx, viewer, fileID)
}

// submissionAttachments は、人が添付先の提出を読めるかを提出の判断で返す（files の Attachments port の実装）。
type submissionAttachments struct{ svc *subapp.Service }

func (a submissionAttachments) CanRead(ctx context.Context, viewer uuid.UUID, isAdmin bool, fileID uuid.UUID) (bool, error) {
	return a.svc.ReadableAttachment(ctx, subapp.Viewer{PersonID: viewer, IsAdmin: isAdmin}, fileID)
}

// FilesHandler は /api/v1/files（添付ファイル）。
type FilesHandler struct{ Svc *filesapp.Service }

// filesProblem は添付ファイルのエラーを応答に対応させる（problemOf から呼ぶ）。
func filesProblem(err error) (status int, typ, title string, ok bool) {
	switch {
	case errors.Is(err, filesdomain.ErrNotAllowed):
		return http.StatusBadRequest, "file-not-allowed", "this file type is not allowed", true
	case errors.Is(err, filesdomain.ErrMacro):
		return http.StatusBadRequest, "file-macro", "files with macros are not allowed", true
	case errors.Is(err, filesdomain.ErrTooLarge):
		return http.StatusRequestEntityTooLarge, "file-too-large", "the file is too large", true
	case errors.Is(err, filesdomain.ErrSizeMismatch):
		return http.StatusBadRequest, "file-size-mismatch", "the uploaded file does not match the declared size", true
	case errors.Is(err, filesdomain.ErrUploadIncomplete):
		return http.StatusConflict, "file-upload-incomplete", "the file has not been uploaded yet", true
	case errors.Is(err, filesdomain.ErrNotClean):
		return http.StatusConflict, "file-not-clean", "this file has not passed scanning", true
	case errors.Is(err, filesdomain.ErrNotFound):
		return http.StatusNotFound, "not-found", "not found", true
	case errors.Is(err, filesdomain.ErrEncryptionUnavailable):
		return http.StatusServiceUnavailable, "sensitive-unavailable", "the encryption key for sensitive files is not configured", true
	case errors.Is(err, filesdomain.ErrStorageUnavailable):
		return http.StatusServiceUnavailable, "storage-unavailable", "the file storage is not configured", true
	case errors.Is(err, filesdomain.ErrPreviewNotReady):
		return http.StatusNotFound, "preview-not-ready", "the preview is not ready", true
	case errors.Is(err, filesdomain.ErrThumbnailNotReady):
		return http.StatusNotFound, "thumbnail-not-ready", "the thumbnail is not ready", true
	}
	return 0, "", "", false
}

func fileOut(f filesapp.File) api.AttachedFile {
	has := f.HasThumbnail()
	return api.AttachedFile{Id: f.ID, Name: f.Name, Kind: api.AttachedFileKind(f.Kind), Size: f.Size, Sha256: f.SHA256, Status: api.AttachedFileStatus(f.Status),
		Encrypted: f.Encrypted, PreviewStatus: api.AttachedFilePreviewStatus(f.PreviewStatus), HasThumbnail: &has}
}

// UploadFile は添付ファイルを受け付ける（直接の送信。種類の検査と、検査を通す）。
func (h *FilesHandler) UploadFile(ctx context.Context, req api.UploadFileRequestObject) (api.UploadFileResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("files: not authenticated")
	}
	f, err := h.Svc.Upload(ctx, by.PersonID, req.Body.Name, req.Body.ContentBase64)
	if err != nil {
		return nil, err
	}
	return api.UploadFile201JSONResponse(fileOut(f)), nil
}

// PresignFile は添付の送り方を決め、署名付き PUT を出す（11-FR-50）。R2 がない・要配慮のときは direct（POST /files）を返す。
func (h *FilesHandler) PresignFile(ctx context.Context, req api.PresignFileRequestObject) (api.PresignFileResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("files: not authenticated")
	}
	direct := func(reason api.PresignFileResponseReason) api.PresignFile200JSONResponse {
		return api.PresignFile200JSONResponse{Mode: api.Direct, Reason: &reason}
	}
	if !h.Svc.CanPresign() {
		return direct(api.NotConfigured), nil
	}
	ct := ""
	if req.Body.ContentType != nil {
		ct = *req.Body.ContentType
	}
	res, err := h.Svc.Presign(ctx, by.PersonID, req.Body.Name, req.Body.Size, ct)
	if err != nil {
		return nil, err
	}
	id := openapi_types.UUID(res.File.ID)
	method := api.PUT
	headers := res.Put.Headers
	exp := res.Put.ExpiresAt
	url := res.Put.URL
	return api.PresignFile200JSONResponse{Mode: api.Presigned, FileId: &id, Method: &method, Url: &url, Headers: &headers, ExpiresAt: &exp}, nil
}

// CompleteFile は署名付き PUT で送られた中身を検める（種類・マクロ・付属情報・検査）。
func (h *FilesHandler) CompleteFile(ctx context.Context, req api.CompleteFileRequestObject) (api.CompleteFileResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("files: not authenticated")
	}
	f, err := h.Svc.Complete(ctx, by.PersonID, req.Id)
	if err != nil {
		return nil, err
	}
	return api.CompleteFile200JSONResponse(fileOut(f)), nil
}

// GetFile は添付ファイルの情報を返す。
func (h *FilesHandler) GetFile(ctx context.Context, req api.GetFileRequestObject) (api.GetFileResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("files: not authenticated")
	}
	f, err := h.Svc.Get(ctx, by.PersonID, by.IsAdmin, req.Id)
	if err != nil {
		return nil, err
	}
	return api.GetFile200JSONResponse(fileOut(f)), nil
}

// DownloadFile は検査を通ったファイルの中身を返す（base64）。part=preview のときは PDF の見本を返す。
func (h *FilesHandler) DownloadFile(ctx context.Context, req api.DownloadFileRequestObject) (api.DownloadFileResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("files: not authenticated")
	}
	// part=preview は PDF の見本（docx・xlsx の変換）。File は元のファイルの情報のまま（12-FR-36）
	if req.Params.Part != nil && *req.Params.Part == api.DownloadFileParamsPartPreview {
		data, f, err := h.Svc.Preview(ctx, by.PersonID, by.IsAdmin, req.Id)
		if err != nil {
			return nil, err
		}
		return api.DownloadFile200JSONResponse{File: fileOut(f), ContentBase64: data}, nil
	}
	data, f, err := h.Svc.Download(ctx, by.PersonID, by.IsAdmin, req.Id)
	if err != nil {
		return nil, err
	}
	return api.DownloadFile200JSONResponse{File: fileOut(f), ContentBase64: data}, nil
}

// DownloadFileRaw は検査を通ったファイルの中身を、そのままのバイト列で返す（11-FR-54）。
// 配信の口（FILES_PUBLIC_ORIGIN）があれば、署名付きの URL へ 302 で送る。なければ KOS の口から返す。
func (h *FilesHandler) DownloadFileRaw(ctx context.Context, req api.DownloadFileRawRequestObject) (api.DownloadFileRawResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("files: not authenticated")
	}
	inline := req.Params.Inline != nil && *req.Params.Inline
	if h.Svc.Delivery != nil {
		loc, _, err := h.Svc.Link(ctx, by.PersonID, by.IsAdmin, req.Id, filesapp.PartFile, inline)
		if err != nil {
			return nil, err
		}
		return redirectTo(loc), nil
	}
	data, f, err := h.Svc.Download(ctx, by.PersonID, by.IsAdmin, req.Id)
	if err != nil {
		return nil, err
	}
	return rawFileResponse{file: f, data: data, inline: inline}, nil
}

// PreviewFile は添付の PDF の見本を画面内に出す（11-FR-52）。見本がなければ 404。配信の口があれば 302（PDF は inline）。
func (h *FilesHandler) PreviewFile(ctx context.Context, req api.PreviewFileRequestObject) (api.PreviewFileResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("files: not authenticated")
	}
	if h.Svc.Delivery != nil {
		loc, _, err := h.Svc.Link(ctx, by.PersonID, by.IsAdmin, req.Id, filesapp.PartPreview, true)
		if err != nil {
			return nil, err
		}
		return redirectTo(loc), nil
	}
	data, f, err := h.Svc.Preview(ctx, by.PersonID, by.IsAdmin, req.Id)
	if err != nil {
		return nil, err
	}
	return previewResponse{name: f.Name, data: data}, nil
}

// DownloadThumbnail は画像のサムネイル（JPEG）を返す（11-FR-54）。配信の口があれば 302。
func (h *FilesHandler) DownloadThumbnail(ctx context.Context, req api.DownloadThumbnailRequestObject) (api.DownloadThumbnailResponseObject, error) {
	by := port.PrincipalFrom(ctx)
	if by == nil {
		return nil, errors.New("files: not authenticated")
	}
	if h.Svc.Delivery != nil {
		loc, _, err := h.Svc.Link(ctx, by.PersonID, by.IsAdmin, req.Id, filesapp.PartThumb, true)
		if err != nil {
			return nil, err
		}
		return redirectTo(loc), nil
	}
	data, _, err := h.Svc.Thumbnail(ctx, by.PersonID, by.IsAdmin, req.Id)
	if err != nil {
		return nil, err
	}
	return thumbResponse{data: data}, nil
}

// redirectTo は配信の口の URL への 302（Location つき）。三つの操作の応答に共通で使う。
type redirectTo string

func (r redirectTo) VisitDownloadFileRawResponse(w http.ResponseWriter) error {
	return writeRedirect(w, string(r))
}

func (r redirectTo) VisitPreviewFileResponse(w http.ResponseWriter) error {
	return writeRedirect(w, string(r))
}

func (r redirectTo) VisitDownloadThumbnailResponse(w http.ResponseWriter) error {
	return writeRedirect(w, string(r))
}

// writeRedirect は 302 を書く。署名付きの URL なので、応答そのものは共有のキャッシュに残さない。
func writeRedirect(w http.ResponseWriter, loc string) error {
	h := w.Header()
	h.Set("Location", loc)
	h.Set("Cache-Control", "private, no-store")
	h.Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(http.StatusFound)
	return nil
}

// thumbResponse はサムネイル（JPEG）を書く応答（KOS の口から配る場合）。
type thumbResponse struct{ data []byte }

func (t thumbResponse) VisitDownloadThumbnailResponse(w http.ResponseWriter) error {
	h := w.Header()
	h.Set("Content-Type", "image/jpeg")
	h.Set("Content-Disposition", httpx.ContentDisposition("inline", "thumbnail.jpg"))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Length", strconv.Itoa(len(t.data)))
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(t.data)
	return err
}

// previewResponse は見本の PDF を書く応答。見本は PDF なので、ファイル名の拡張子を .pdf にして inline で出す。
type previewResponse struct {
	name string
	data []byte
}

func (p previewResponse) VisitPreviewFileResponse(w http.ResponseWriter) error {
	h := w.Header()
	h.Set("Content-Type", "application/pdf")
	h.Set("Content-Disposition", httpx.ContentDisposition("inline", filesapp.PreviewName(p.name)))
	h.Set("Content-Security-Policy", "sandbox")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-store")
	h.Set("Content-Length", strconv.Itoa(len(p.data)))
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(p.data)
	return err
}

// rawFileResponse は中身をそのまま書く応答。ヘッダーは setRawFileHeaders で決める。
type rawFileResponse struct {
	file   filesapp.File
	data   []byte
	inline bool
}

func (r rawFileResponse) VisitDownloadFileRawResponse(w http.ResponseWriter) error {
	setRawFileHeaders(w.Header(), r.file, r.inline)
	w.Header().Set("Content-Length", strconv.Itoa(len(r.data)))
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(r.data)
	return err
}

// setRawFileHeaders は中身の応答ヘッダーを決める（11-FR-54）。
// 種類は中身から決めた値。PDF を画面内に出すときだけ inline にし、sandbox の CSP をつける。
// 常に nosniff と no-store（個人の書類を共有のキャッシュに残さない）。
func setRawFileHeaders(h http.Header, f filesapp.File, inline bool) {
	h.Set("Content-Type", filesapp.MIMEOf(f.Kind))
	if inline && f.Kind == "pdf" {
		h.Set("Content-Disposition", httpx.ContentDisposition("inline", f.Name))
		h.Set("Content-Security-Policy", "sandbox")
	} else {
		h.Set("Content-Disposition", httpx.ContentDisposition("attachment", f.Name))
	}
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-store")
}
