package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fumikun/hr/libs/go/platform/httpx"
)

// パスワードを返す旧 URL は圧縮しない（SPEC-01 §7 の BREACH 対策）。ほかの旧 URL は圧縮する。
func TestLegacySecretRoutesAreNotCompressed(t *testing.T) {
	h := httpx.Compress(httpx.CompressOptions{Skip: noCompressLegacy})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, strings.Repeat(`{"name":"高専祭"},`, 300))
	}))
	for path, want := range map[string]string{
		"/api/admin/users": "zstd", "/api/app/buddycom": "", "/api/admin/buddycom/users/1": "",
	} {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Accept-Encoding", "gzip, zstd")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if got := w.Header().Get("Content-Encoding"); got != want {
			t.Errorf("%s の圧縮 = %q, want %q", path, got, want)
		}
	}
}
