package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// CSRF の二段目（SPEC-19 19-FR-20）: 状態を変える要求は、自分のオリジンか、JSON の本文だけ。
func TestSameOriginAndJSONOnly(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	h := Chain(ok, SameOrigin("https://hr.example.test"), JSONOnly("/api/v1/files"))
	post := func(path, ct, origin, fetchSite, body string) int {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		if ct != "" {
			r.Header.Set("Content-Type", ct)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if fetchSite != "" {
			r.Header.Set("Sec-Fetch-Site", fetchSite)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Code
	}
	cases := []struct {
		name string
		code int
		got  int
	}{
		{"same-origin JSON", 200, post("/api/v1/x", "application/json; charset=utf-8", "", "same-origin", `{}`)},
		{"no Sec-Fetch-Site but own Origin", 200, post("/api/v1/x", "application/json", "https://hr.example.test", "", `{}`)},
		{"no Sec-Fetch-Site and no Origin", 403, post("/api/v1/x", "application/json", "", "", `{}`)},
		{"cross-site", 403, post("/api/v1/x", "application/json", "https://evil.example.test", "cross-site", `{}`)},
		{"form body", 415, post("/api/v1/x", "application/x-www-form-urlencoded", "", "same-origin", `a=b`)},
		{"file upload is exempt", 200, post("/api/v1/files", "application/pdf", "", "same-origin", `%PDF`)},
		{"no body needs no type", 200, post("/api/v1/x", "", "", "same-origin", "")},
	}
	for _, c := range cases {
		if c.got != c.code {
			t.Errorf("%s: code %d, want %d", c.name, c.got, c.code)
		}
	}
}
