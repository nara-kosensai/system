package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 本文の上限（19-FR-21・23）: 既定は 1MB。名簿の取込だけ 10MB まで。
func TestBodyLimitForRosterImportOnly(t *testing.T) {
	lim := bodyLimitFor(1 << 20)
	cases := map[string]int64{
		"/api/v1/organizations/x/fiscal-years/y/roster-import":         importBodyLimitBytes,
		"/api/v1/organizations/x/fiscal-years/y/roster-import/preview": importBodyLimitBytes,
		"/api/v1/organizations/x/fiscal-years/y/roster-import-jobs":    importBodyLimitBytes,
		"/api/v1/me/data":                1 << 20,
		"/api/v1/organizations/x/roster": 1 << 20,
	}
	for path, want := range cases {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(""))
		if got := lim(r); got != want {
			t.Errorf("%s: limit = %d, want %d", path, got, want)
		}
	}
}
