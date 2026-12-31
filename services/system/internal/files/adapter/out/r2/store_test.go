package r2

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fumikun/hr/services/system/internal/files/domain"
)

// fakeS3 は R2（S3 のパススタイル）の最小の偽物。バケットは "b"。署名は確かめない（署名の中身は URL のクエリで見る）。
type fakeS3 struct {
	mu      sync.Mutex
	objects map[string][]byte
	// lastPUT は最後に受けた PUT の Content-Type と Content-Length（ヘッダーの伝わり方を見る）
	lastContentType   string
	lastContentLength string
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := strings.TrimPrefix(r.URL.Path, "/b/")
	switch r.Method {
	case http.MethodPut:
		body, _ := io.ReadAll(r.Body)
		if int64(len(body)) != r.ContentLength {
			http.Error(w, "length mismatch", http.StatusBadRequest)
			return
		}
		f.lastContentType, f.lastContentLength = r.Header.Get("Content-Type"), r.Header.Get("Content-Length")
		f.objects[key] = body
		w.WriteHeader(http.StatusOK)
	case http.MethodGet, http.MethodHead:
		body, ok := f.objects[key]
		if !ok {
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusNotFound)
			if r.Method == http.MethodGet {
				io.WriteString(w, `<?xml version="1.0"?><Error><Code>NoSuchKey</Code><Message>no</Message></Error>`)
			}
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		if r.Method == http.MethodGet {
			w.Write(body)
		}
	case http.MethodDelete:
		delete(f.objects, key)
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func newTestStore(t *testing.T) (*Store, *fakeS3) {
	t.Helper()
	fake := &fakeS3{objects: map[string][]byte{}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	s := New(Config{Endpoint: srv.URL, Bucket: "b", AccessKeyID: "AKID", SecretAccessKey: "SECRET", HTTPClient: srv.Client()})
	return s, fake
}

// 往復: 置く・読む・大きさ・消す。なければ ErrNotFound（消すのは何度でも nil）。
func TestStoreRoundTrip(t *testing.T) {
	s, _ := newTestStore(t)
	ctx := context.Background()
	if err := s.PutBlob(ctx, "files/x", []byte("hello")); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetBlob(ctx, "files/x")
	if err != nil || string(got) != "hello" {
		t.Fatalf("get: %q %v", got, err)
	}
	if n, err := s.Size(ctx, "files/x"); err != nil || n != 5 {
		t.Fatalf("size: %d %v", n, err)
	}
	if _, err := s.GetBlob(ctx, "files/none"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing get: %v", err)
	}
	if _, err := s.Size(ctx, "files/none"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing size: %v", err)
	}
	if err := s.DeleteBlob(ctx, "files/x"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteBlob(ctx, "files/x"); err != nil {
		t.Fatalf("second delete should be nil: %v", err)
	}
	if _, err := s.GetBlob(ctx, "files/x"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}

// 署名付き PUT: 5分（X-Amz-Expires=300）、Content-Type と Content-Length を署名に含める。
// Headers に返すのは Content-Type（利用者が送る値）。署名した URL で PUT すると中身が R2 に入る。
func TestPresignPutSignsTypeAndLength(t *testing.T) {
	s, fake := newTestStore(t)
	ctx := context.Background()
	body := []byte("%PDF-1.4 test")
	put, err := s.PresignPut(ctx, "files/abc", "application/pdf", int64(len(body)), 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(put.URL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("X-Amz-Expires") != "300" {
		t.Fatalf("expires = %q", q.Get("X-Amz-Expires"))
	}
	signed := q.Get("X-Amz-SignedHeaders")
	for _, h := range []string{"content-type", "content-length", "host"} {
		if !strings.Contains(signed, h) {
			t.Errorf("X-Amz-SignedHeaders %q lacks %s", signed, h)
		}
	}
	if put.Headers["Content-Type"] != "application/pdf" {
		t.Fatalf("headers = %v", put.Headers)
	}
	if _, ok := put.Headers["Content-Length"]; ok {
		t.Fatal("Content-Length is set by the browser and must not be a header to send")
	}
	req, _ := http.NewRequest(http.MethodPut, put.URL, bytes.NewReader(body))
	req.Header.Set("Content-Type", put.Headers["Content-Type"])
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT status %d", resp.StatusCode)
	}
	if fake.lastContentType != "application/pdf" || fake.lastContentLength != strconv.Itoa(len(body)) {
		t.Fatalf("PUT headers: type=%q length=%q", fake.lastContentType, fake.lastContentLength)
	}
	if got, err := s.GetBlob(ctx, "files/abc"); err != nil || string(got) != string(body) {
		t.Fatalf("presigned PUT did not store the body: %q %v", got, err)
	}
}

// 接続先の形: パススタイル（/バケット/鍵）で、region は auto。
func TestRequestsArePathStyle(t *testing.T) {
	var seen string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.URL.Path + " " + r.Header.Get("Authorization")
		w.Header().Set("Content-Length", "0")
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	s := New(Config{Endpoint: srv.URL, Bucket: "bkt", AccessKeyID: "AKID", SecretAccessKey: "SECRET", HTTPClient: srv.Client()})
	_, _ = s.Size(context.Background(), "files/k")
	if !strings.HasPrefix(seen, "/bkt/files/k ") || !strings.Contains(seen, "/auto/s3/aws4_request") {
		t.Fatalf("request = %q", seen)
	}
}
