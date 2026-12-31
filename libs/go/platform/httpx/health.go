package httpx

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// Check は準備の確認の1項目。nil なら正常。
type Check func(ctx context.Context) error

// Healthz はプロセスが生きているかを返す（01-FR-15）。
func Healthz() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
}

// Readyz はすべての確認が通れば 200、どれかが失敗すれば 503 を返す。
// 応答には失敗した項目の名前だけを出す（内部のエラー文は出さない）。
func Readyz(checks map[string]Check, draining func() bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		failed := []string{}
		if draining != nil && draining() {
			failed = append(failed, "draining")
		}
		for name, c := range checks {
			if err := c(ctx); err != nil {
				failed = append(failed, name)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if len(failed) > 0 {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": len(failed) == 0, "failed": failed})
	})
}
