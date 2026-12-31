package httpx

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 長さが不明の要求（Cloudflare Tunnel を通ったもの）は、本文が空なら通し、あれば JSON だけを通す。
func TestJSONOnlyUnknownLength(t *testing.T) {
	ts := httptest.NewServer(JSONOnly()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		_, _ = w.Write(b)
	})))
	defer ts.Close()
	long := `{"a":"` + strings.Repeat("x", 10_000) + `"}`
	for _, c := range []struct {
		name, method, ct, body string
		code                   int
	}{
		{"empty PUT", http.MethodPut, "", "", 200},
		{"empty POST", http.MethodPost, "", "", 200},
		{"JSON body is kept", http.MethodPost, "application/json", long, 200},
		{"form body", http.MethodPost, "application/x-www-form-urlencoded", "a=b", 415},
		{"body without a type", http.MethodPut, "", "{}", 415},
	} {
		t.Run(c.name, func(t *testing.T) {
			// io.Reader だけを渡すと長さが分からず、chunked で送る
			req, err := http.NewRequest(c.method, ts.URL, struct{ io.Reader }{strings.NewReader(c.body)})
			if err != nil {
				t.Fatal(err)
			}
			req.TransferEncoding = []string{"chunked"}
			if c.ct != "" {
				req.Header.Set("Content-Type", c.ct)
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = res.Body.Close() }()
			got, _ := io.ReadAll(res.Body)
			if res.StatusCode != c.code {
				t.Fatalf("status %d, want %d", res.StatusCode, c.code)
			}
			if c.code == 200 && string(got) != c.body {
				t.Fatalf("body changed: %d bytes, want %d", len(got), len(c.body))
			}
		})
	}
}
