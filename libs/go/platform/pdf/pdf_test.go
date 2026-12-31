package pdf

import (
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// 受け取った multipart の中身を記録する窓口
type seen struct {
	path   string
	fields map[string]string
	file   string
	body   []byte
}

func fakeGotenberg(t *testing.T, status int, out []byte, got *seen) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		mt, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mt != "multipart/form-data" {
			t.Errorf("content type = %q", r.Header.Get("Content-Type"))
		}
		mr := multipart.NewReader(r.Body, params["boundary"])
		got.path = r.URL.Path
		got.fields = map[string]string{}
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(p)
			if p.FileName() != "" {
				got.file = p.FileName()
				got.body = b
				if p.FormName() != "files" {
					t.Errorf("file field = %q", p.FormName())
				}
				continue
			}
			got.fields[p.FormName()] = string(b)
		}
		w.WriteHeader(status)
		w.Write(out)
	}))
}

func TestHTMLToPDFSendsMultipart(t *testing.T) {
	var got seen
	srv := fakeGotenberg(t, http.StatusOK, []byte("%PDF-1.7 fake"), &got)
	defer srv.Close()
	c := &Client{BaseURL: srv.URL + "/"}
	out, err := c.HTMLToPDF(context.Background(), []byte("<p>提出</p>"), Options{Landscape: true})
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "%PDF-1.7 fake" {
		t.Errorf("out = %q", out)
	}
	if got.path != "/forms/chromium/convert/html" {
		t.Errorf("path = %q", got.path)
	}
	if got.file != "index.html" || string(got.body) != "<p>提出</p>" {
		t.Errorf("file = %q body = %q", got.file, got.body)
	}
	want := map[string]string{"paperWidth": "8.27", "paperHeight": "11.7", "marginTop": "0.4", "marginBottom": "0.4",
		"marginLeft": "0.4", "marginRight": "0.4", "landscape": "true", "printBackground": "true"}
	for k, v := range want {
		if got.fields[k] != v {
			t.Errorf("field %s = %q, want %q", k, got.fields[k], v)
		}
	}
}

func TestOfficeToPDFSendsFileName(t *testing.T) {
	var got seen
	srv := fakeGotenberg(t, http.StatusOK, []byte("%PDF"), &got)
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	if _, err := c.OfficeToPDF(context.Background(), "表.xlsx", []byte("xl")); err != nil {
		t.Fatal(err)
	}
	if got.path != "/forms/libreoffice/convert" || got.file != "表.xlsx" || string(got.body) != "xl" {
		t.Errorf("got %+v", got)
	}
}

func TestNonOKReturnsStatusOnly(t *testing.T) {
	var got seen
	srv := fakeGotenberg(t, http.StatusUnprocessableEntity, []byte("secret input 山田"), &got)
	defer srv.Close()
	c := &Client{BaseURL: srv.URL}
	_, err := c.HTMLToPDF(context.Background(), []byte("x"), Options{})
	if err == nil || !strings.Contains(err.Error(), "422") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "secret") {
		t.Errorf("error includes the response body: %v", err)
	}
}

func TestUnconfiguredIsUnavailable(t *testing.T) {
	var nilClient *Client
	for _, c := range []*Client{nilClient, {BaseURL: ""}} {
		if _, err := c.HTMLToPDF(context.Background(), []byte("x"), Options{}); !errors.Is(err, ErrUnavailable) {
			t.Errorf("HTMLToPDF err = %v", err)
		}
		if _, err := c.OfficeToPDF(context.Background(), "a.docx", nil); !errors.Is(err, ErrUnavailable) {
			t.Errorf("OfficeToPDF err = %v", err)
		}
	}
}

func TestResponseLimit(t *testing.T) {
	big := make([]byte, maxResponse+10)
	var got seen
	srv := fakeGotenberg(t, http.StatusOK, big, &got)
	defer srv.Close()
	c := &Client{BaseURL: srv.URL}
	if _, err := c.HTMLToPDF(context.Background(), []byte("x"), Options{}); err == nil {
		t.Fatal("a response over 50MB was accepted")
	}
}

// 実物の Gotenberg で変換する（GOTENBERG_TEST_URL があるときだけ）
func TestIntegrationChromiumJapanese(t *testing.T) {
	base := os.Getenv("GOTENBERG_TEST_URL")
	if base == "" {
		t.Skip("GOTENBERG_TEST_URL is not set")
	}
	c := &Client{BaseURL: base}
	out, err := c.HTMLToPDF(context.Background(), []byte("<!DOCTYPE html><html lang=\"ja\"><meta charset=\"utf-8\"><body><h1>書類の確認</h1><p>奈良高専祭</p></body></html>"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(out), "%PDF-") {
		t.Fatalf("output does not start with %%PDF-: %q", out[:min(len(out), 16)])
	}
}
