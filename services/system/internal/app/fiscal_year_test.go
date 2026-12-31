package app

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/fumikun/hr/services/system/internal/directory/domain"
)

// 年度の操作の失敗は、決まった問題の種類と状態で返す（10-FR-01）
func TestFiscalYearProblems(t *testing.T) {
	cases := []struct {
		err    error
		status int
		typ    string
	}{
		{domain.ErrFiscalYearInvalid, http.StatusBadRequest, "invalid-fiscal-year"},
		{fmt.Errorf("wrap: %w", domain.ErrFiscalYearExists), http.StatusConflict, "fiscal-year-exists"},
		{domain.ErrInvalidTransition, http.StatusConflict, "invalid-transition"},
	}
	for _, c := range cases {
		status, typ, _, ok := directoryProblem(c.err)
		if !ok || status != c.status || typ != c.typ {
			t.Errorf("%v: %d %s %v（%d %s を期待）", c.err, status, typ, ok, c.status, c.typ)
		}
	}
}
