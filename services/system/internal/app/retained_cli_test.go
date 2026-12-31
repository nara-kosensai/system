package app_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/fumikun/hr/libs/go/platform/config"
	"github.com/fumikun/hr/services/system/internal/app"
)

// TestSendRetainedNeedsAccountsIssuer は、`hr accounts send-retained` が Kosensai ID の設定なしでは、
// 何も送らずに分かる形で失敗することを確かめる（DB には触れない）。
func TestSendRetainedNeedsAccountsIssuer(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	_, err := app.RunSendRetained(context.Background(), &config.Config{}, nil, log)
	if err == nil || !strings.Contains(err.Error(), "ACCOUNTS_ISSUER") {
		t.Fatalf("err = %v", err)
	}
}
