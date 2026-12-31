package app

import (
	"bytes"
	"context"
	"testing"

	"github.com/fumikun/hr/services/system/internal/buddycom/domain"
)

// 新しい鍵がなく旧い鍵だけのときは、旧い形で書き、旧い形で読む（Hono に戻しても読める）
func TestLegacyOnlyKeepsLegacyFormat(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	s := &Service{Legacy: key}
	if !s.Enabled() {
		t.Fatal("旧い鍵だけでも有効のはず")
	}
	ctx := context.Background()
	enc, err := s.sealPassword(ctx, "10001", "pw-1")
	if err != nil {
		t.Fatal(err)
	}
	if pw, err := domain.DecryptLegacy(key, "10001", enc); err != nil || pw != "pw-1" {
		t.Fatalf("旧い形で読めない: %q %v", pw, err)
	}
	if pw, err := s.openPassword(ctx, "10001", enc); err != nil || pw != "pw-1" {
		t.Fatalf("open: %q %v", pw, err)
	}
	if (&Service{}).Enabled() {
		t.Fatal("鍵がなければ無効のはず")
	}
}
