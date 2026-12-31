package app

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestPutRetainedScopeAndStatus は、KOS の一覧の口の権限（スコープ）と、決まりに合わない送り方の応答を確かめる。
func TestPutRetainedScopeAndStatus(t *testing.T) {
	r := newProvRig(t)
	path := "/api/v1/internal/accounts/retained"
	prov := r.token("accounts:account.provision")
	now := time.Now().UTC().Truncate(time.Second)
	person := uuid.New().String()
	body := func(at time.Time, ids ...string) string {
		return `{"generatedAt":"` + at.Format(time.RFC3339) + `","personIds":["` + strings.Join(ids, `","`) + `"]}`
	}

	if got, _ := r.do(http.MethodPut, path, "", body(now, person)); got != http.StatusUnauthorized {
		t.Fatalf("no token: %d (want 401)", got)
	}
	if got, _ := r.do(http.MethodPut, path, r.token("accounts:buddycom.read"), body(now, person)); got != http.StatusForbidden {
		t.Fatalf("wrong scope: %d (want 403)", got)
	}
	if got, b := r.do(http.MethodPut, path, prov, body(now, person)); got != http.StatusNoContent {
		t.Fatalf("put: %d %s", got, b)
	}
	// 空の一覧は受けない（全員が休眠の対象になるため）
	if got, _ := r.do(http.MethodPut, path, prov, `{"generatedAt":"`+now.Format(time.RFC3339)+`","personIds":[]}`); got != http.StatusBadRequest {
		t.Fatalf("empty list: %d (want 400)", got)
	}
	// 今の一覧より古い時刻の一覧は、置き換えない
	if got, b := r.do(http.MethodPut, path, prov, body(now.Add(-time.Hour), uuid.New().String())); got != http.StatusConflict || !strings.Contains(string(b), "retained-older") {
		t.Fatalf("older list: %d %s (want 409 retained-older)", got, b)
	}
	// 同じ時刻の再送は置き換える（件数は1のまま）
	if got, b := r.do(http.MethodPut, path, prov, body(now, person, person)); got != http.StatusNoContent {
		t.Fatalf("repeat: %d %s", got, b)
	}
	var n int
	if err := r.pool.QueryRow(context.Background(), `SELECT count(*) FROM retained_person`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("retained_person: %d %v", n, err)
	}
}
