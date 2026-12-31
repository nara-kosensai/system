package pdf

import (
	"context"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Merge は /forms/pdfengines/merge に、順番どおりに files を送る
func TestMergeSendsFilesInOrder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/forms/pdfengines/merge" {
			t.Errorf("path = %s", r.URL.Path)
		}
		mt, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if mt != "multipart/form-data" {
			t.Fatalf("content-type = %s", mt)
		}
		mr := multipart.NewReader(r.Body, params["boundary"])
		var names []string
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			b, _ := io.ReadAll(p)
			names = append(names, p.FileName()+"="+string(b))
		}
		if strings.Join(names, ",") != "a.pdf=A,b.pdf=B" {
			t.Errorf("files = %v", names)
		}
		_, _ = w.Write([]byte("MERGED"))
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	out, err := c.Merge(context.Background(), []File{{Name: "a.pdf", Data: []byte("A")}, {Name: "b.pdf", Data: []byte("B")}})
	if err != nil || string(out) != "MERGED" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	var nilClient *Client
	if _, err := nilClient.Merge(context.Background(), []File{{Name: "a.pdf", Data: []byte("A")}}); err != ErrUnavailable {
		t.Fatalf("nil client err = %v", err)
	}
}
