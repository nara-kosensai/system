package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/libs/go/platform/httpx"
	"github.com/fumikun/hr/services/system/internal/api"
	filesapp "github.com/fumikun/hr/services/system/internal/files/app"
	filesdomain "github.com/fumikun/hr/services/system/internal/files/domain"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

// memStore は files の Store と、DB（backend db）と R2（backend r2）の Storage・Presigner を兼ねる試験用の偽物。
type memStore struct {
	files    map[uuid.UUID]filesapp.File
	blobs    map[string][]byte
	presigns int
}

func newMemStore() *memStore {
	return &memStore{files: map[uuid.UUID]filesapp.File{}, blobs: map[string][]byte{}}
}

func (m *memStore) Backend() string                                     { return filesapp.BackendDB }
func (m *memStore) PutBlob(_ context.Context, k string, d []byte) error { m.blobs[k] = d; return nil }
func (m *memStore) GetBlob(_ context.Context, k string) ([]byte, error) {
	d, ok := m.blobs[k]
	if !ok {
		return nil, filesdomain.ErrNotFound
	}
	return d, nil
}
func (m *memStore) DeleteBlob(_ context.Context, k string) error { delete(m.blobs, k); return nil }
func (m *memStore) PresignPut(_ context.Context, key, ct string, size int64, ttl time.Duration) (filesapp.PresignedPut, error) {
	m.presigns++
	return filesapp.PresignedPut{URL: "https://r2.example/b/" + key + "?X-Amz-Expires=300", Headers: map[string]string{"Content-Type": ct}, ExpiresAt: time.Now().Add(ttl)}, nil
}
func (m *memStore) Size(_ context.Context, k string) (int64, error) {
	d, ok := m.blobs[k]
	if !ok {
		return 0, filesdomain.ErrNotFound
	}
	return int64(len(d)), nil
}
func (m *memStore) InsertFile(_ context.Context, f filesapp.File) error {
	if f.Backend == "" {
		f.Backend, f.Key = filesapp.BackendDB, f.ID.String()
	}
	m.files[f.ID] = f
	return nil
}
func (m *memStore) FileByID(_ context.Context, id uuid.UUID) (filesapp.File, error) {
	f, ok := m.files[id]
	if !ok {
		return filesapp.File{}, filesdomain.ErrNotFound
	}
	f.PreviewStatus = filesapp.PreviewNone
	return f, nil
}
func (m *memStore) SetFileStatus(_ context.Context, id uuid.UUID, status, reason string, at time.Time) error {
	f := m.files[id]
	f.Status, f.RejectReason, f.UpdatedAt = status, reason, at
	m.files[id] = f
	return nil
}
func (m *memStore) UpdateFileInfo(_ context.Context, f filesapp.File) error {
	cur := m.files[f.ID]
	cur.Kind, cur.Size, cur.SHA256, cur.ThumbKey = f.Kind, f.Size, f.SHA256, f.ThumbKey
	m.files[f.ID] = cur
	return nil
}
func (m *memStore) DeleteOrphans(context.Context, time.Time, time.Time) (int64, error) { return 0, nil }
func (m *memStore) ListPurgeable(context.Context, time.Time, int) ([]filesapp.File, error) {
	return nil, nil
}
func (m *memStore) DeleteRow(_ context.Context, id uuid.UUID) error { delete(m.files, id); return nil }
func (m *memStore) ListBackend(context.Context, string, uuid.UUID, int) ([]filesapp.File, error) {
	return nil, nil
}
func (m *memStore) SwitchBackend(context.Context, uuid.UUID, string, string, time.Time) error {
	return nil
}
func (m *memStore) InsertPreview(context.Context, uuid.UUID, time.Time) error { return nil }
func (m *memStore) PreviewByID(context.Context, uuid.UUID) (string, []byte, error) {
	return filesapp.PreviewNone, nil, nil
}
func (m *memStore) WorkPreview(context.Context, func(context.Context, filesapp.PreviewJob) filesapp.PreviewResult) (bool, error) {
	return false, nil
}

type rejectScan struct{}

func (rejectScan) Scan(context.Context, []byte) (bool, string) { return false, "疑い" }

var fixedNow = time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

func deliveryService(t *testing.T, st *memStore, now *time.Time) *filesapp.Service {
	t.Helper()
	key := bytes.Repeat([]byte{5}, 32)
	return &filesapp.Service{Store: st, Blobs: st, Scanner: filesapp.PassScanner{}, Attachments: nil,
		Delivery: filesapp.NewDelivery("https://files.nara-kosensai.com", key, func() time.Time { return *now }),
		Now:      func() time.Time { return *now }}
}

// 配信の口（11-FR-54）: 署名が正しければ中身を出し、ヘッダーを決める。期限切れは 410、壊れた署名は 404、検査で止まったものは 409。
func TestFilesDeliveryHeadersAndStatuses(t *testing.T) {
	ctx := context.Background()
	st := newMemStore()
	now := fixedNow
	svc := deliveryService(t, st, &now)
	owner := uuid.New()
	pdf := []byte("%PDF-1.4 the signed form")
	f, err := svc.Upload(ctx, owner, "誓約書 1.pdf", pdf)
	if err != nil || f.Status != "clean" {
		t.Fatalf("upload: %+v %v", f, err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /f/{token}", filesDeliver(svc, slog.New(slog.NewTextHandler(io.Discard, nil)), "https://hr.nara-kosensai.com"))

	url, _ := svc.Delivery.Issue(filesapp.Grant{FileID: f.ID, Part: filesapp.PartFile, Person: owner, Inline: true})
	token := strings.TrimPrefix(url, "https://files.nara-kosensai.com/f/")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/f/"+token, nil))
	if rec.Code != http.StatusOK || rec.Body.String() != string(pdf) {
		t.Fatalf("status %d body %q", rec.Code, rec.Body.String())
	}
	h := rec.Header()
	checks := map[string]string{
		"Content-Type":                 "application/pdf",
		"X-Content-Type-Options":       "nosniff",
		"Cache-Control":                "private, no-store",
		"Referrer-Policy":              "no-referrer",
		"Cross-Origin-Resource-Policy": "same-site",
		"X-Robots-Tag":                 "noindex",
		"Content-Security-Policy":      "default-src 'none'; sandbox; frame-ancestors https://hr.nara-kosensai.com",
	}
	for k, want := range checks {
		if h.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, h.Get(k), want)
		}
	}
	// 日本語の名前は filename* に、ASCII の filename は読める形に
	if cd := h.Get("Content-Disposition"); !strings.HasPrefix(cd, "inline; filename=") || !strings.Contains(cd, "filename*=UTF-8''%E8%AA%93") {
		t.Errorf("Content-Disposition = %q", cd)
	}

	// 添付（inline を求めない）は attachment
	url2, _ := svc.Delivery.Issue(filesapp.Grant{FileID: f.ID, Part: filesapp.PartFile, Person: owner, Inline: false})
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/f/"+strings.TrimPrefix(url2, "https://files.nara-kosensai.com/f/"), nil))
	if !strings.HasPrefix(rec2.Header().Get("Content-Disposition"), "attachment;") {
		t.Errorf("not attachment: %q", rec2.Header().Get("Content-Disposition"))
	}

	// 期限切れ → 410
	now = now.Add(LinkTTLForTest + time.Second)
	rec3 := httptest.NewRecorder()
	mux.ServeHTTP(rec3, httptest.NewRequest(http.MethodGet, "/f/"+token, nil))
	if rec3.Code != http.StatusGone {
		t.Fatalf("expired: %d", rec3.Code)
	}
	now = fixedNow

	// 壊れた署名 → 404
	rec4 := httptest.NewRecorder()
	mux.ServeHTTP(rec4, httptest.NewRequest(http.MethodGet, "/f/"+token[:len(token)-3]+"xyz", nil))
	if rec4.Code != http.StatusNotFound {
		t.Fatalf("tampered: %d", rec4.Code)
	}

	// 検査で止まったものは、署名があっても配らない（409）
	bad := &filesapp.Service{Store: st, Blobs: st, Scanner: rejectScan{}, Delivery: svc.Delivery, Now: func() time.Time { return now }}
	r, _ := bad.Upload(ctx, owner, "x.pdf", pdf)
	burl, _ := svc.Delivery.Issue(filesapp.Grant{FileID: r.ID, Part: filesapp.PartFile, Person: owner})
	rec5 := httptest.NewRecorder()
	mux.ServeHTTP(rec5, httptest.NewRequest(http.MethodGet, "/f/"+strings.TrimPrefix(burl, "https://files.nara-kosensai.com/f/"), nil))
	if rec5.Code != http.StatusConflict {
		t.Fatalf("rejected served: %d", rec5.Code)
	}
}

// LinkTTLForTest は配信の URL の有効期間（filesapp.LinkTTL と同じ5分。テストで時計を進めるため）。
const LinkTTLForTest = 5 * time.Minute

// 配信の口の CSP（sandbox と frame-ancestors）は、添付・PDF のどちらでも付く。
func TestSetDeliveryHeadersAlwaysSandboxed(t *testing.T) {
	h := http.Header{}
	setDeliveryHeaders(h, filesapp.Delivered{ContentType: "image/jpeg", Filename: "thumbnail.jpg", Inline: true}, "https://hr.example")
	if !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") || h.Get("Content-Disposition") != `inline; filename="thumbnail.jpg"; filename*=UTF-8''thumbnail.jpg` {
		t.Fatalf("headers: %v", h)
	}
}

// 中継の 302（KOS の口）: Location と、キャッシュさせない・紹介元を出さないヘッダー。
func TestRedirectToDeliveryOrigin(t *testing.T) {
	rec := httptest.NewRecorder()
	if err := redirectTo("https://files.nara-kosensai.com/f/tok").VisitDownloadFileRawResponse(rec); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "https://files.nara-kosensai.com/f/tok" ||
		rec.Header().Get("Cache-Control") != "private, no-store" || rec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("redirect: %d %v", rec.Code, rec.Header())
	}
}

// 送り方（11-FR-50）: R2 がなければ direct（理由つき）。要配慮も direct。R2 があれば presigned（PUT・5分の URL・ヘッダー）。
func TestPresignFileResponse(t *testing.T) {
	ctx := port.WithPrincipal(context.Background(), &port.Principal{PersonID: uuid.New()})
	st := newMemStore()
	now := fixedNow
	plain := &filesapp.Service{Store: st, Blobs: st, Scanner: filesapp.PassScanner{}, Now: func() time.Time { return now }}
	h := &FilesHandler{Svc: plain}
	res, err := h.PresignFile(ctx, api.PresignFileRequestObject{Body: &api.PresignFileRequest{Name: "a.pdf", Size: 10}})
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := res.(api.PresignFile200JSONResponse); !ok || r.Mode != api.Direct || r.Reason == nil || *r.Reason != api.NotConfigured {
		t.Fatalf("without R2: %+v", res)
	}

	withR2 := &filesapp.Service{Store: st, Blobs: st, Objects: st, Presigner: st, Scanner: filesapp.PassScanner{}, Now: func() time.Time { return now }}
	h2 := &FilesHandler{Svc: withR2}
	ct := "application/pdf"
	res, err = h2.PresignFile(ctx, api.PresignFileRequestObject{Body: &api.PresignFileRequest{Name: "a.pdf", Size: 10, ContentType: &ct}})
	if err != nil {
		t.Fatal(err)
	}
	r := res.(api.PresignFile200JSONResponse)
	if r.Mode != api.Presigned || r.Method == nil || *r.Method != api.PUT || r.Url == nil || r.FileId == nil || (*r.Headers)["Content-Type"] != "application/pdf" || r.ExpiresAt == nil {
		t.Fatalf("presigned: %+v", r)
	}
	if st.presigns != 1 {
		t.Fatalf("presigns = %d", st.presigns)
	}
	// 上限の超過は問題（413）として返る
	_, err = h2.PresignFile(ctx, api.PresignFileRequestObject{Body: &api.PresignFileRequest{Name: "a.pdf", Size: filesdomain.MaxSize + 1}})
	if !errors.Is(err, filesdomain.ErrTooLarge) {
		t.Fatalf("too large: %v", err)
	}
}

// CSP に足す別オリジン（11-FR-54・50）: 配信の口と R2 のエンドポイントだけ。設定がなければ何も足さない。
func TestCSPOriginsFromConfig(t *testing.T) {
	if x := cspOrigins(&config.Config{}); len(x.Img)+len(x.Frame)+len(x.Connect) != 0 {
		t.Fatalf("nothing configured should add nothing: %+v", x)
	}
	x := cspOrigins(&config.Config{FilesPublicOrigin: "https://files.nara-kosensai.com", R2Endpoint: "https://acc.r2.cloudflarestorage.com"})
	if len(x.Img) != 1 || x.Img[0] != "https://files.nara-kosensai.com" || len(x.Frame) != 1 || len(x.Connect) != 1 || x.Connect[0] != "https://acc.r2.cloudflarestorage.com" {
		t.Fatalf("origins: %+v", x)
	}
	// 同じ httpx の型で受けられる
	var _ httpx.CSPOrigins = x
	// FedCM: Kosensai ID の origin を connect-src に足す（SPEC-07）
	y := cspOrigins(&config.Config{AccountsIssuer: "https://accounts.nara-kosensai.com"})
	if len(y.Connect) != 1 || y.Connect[0] != "https://accounts.nara-kosensai.com" {
		t.Fatalf("accounts origin: %+v", y)
	}
}

// 配信の口は、FILES_PUBLIC_ORIGIN がなければ開かない。
func TestFilesHostOffWithoutOrigin(t *testing.T) {
	if h := ProvideFilesHost(&config.Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)), &filesapp.Service{}); h != nil {
		t.Fatal("the files host must not open without FILES_PUBLIC_ORIGIN")
	}
}
