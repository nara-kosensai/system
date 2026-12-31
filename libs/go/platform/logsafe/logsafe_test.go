package logsafe

import (
	"log/slog"
	"strings"
	"testing"
)

// ログの安全（19-FR-22）: 改行は消え、長い値は切られ、秘密情報の属性は伏せられる。
func TestSafeAndRedact(t *testing.T) {
	if got := Safe("a\nb\tc\u2028d"); got != "a?b?c?d" {
		t.Errorf("control chars: %q", got)
	}
	if got := Safe(strings.Repeat("x", 500)); len([]rune(got)) != MaxLen {
		t.Errorf("length = %d, want %d", len([]rune(got)), MaxLen)
	}
	if a := ReplaceAttr(nil, slog.String("sessionToken", "abc")); a.Value.String() != Redacted {
		t.Errorf("token not redacted: %v", a.Value)
	}
	if a := ReplaceAttr(nil, slog.String("reason", "bad\nline")); a.Value.String() != "bad?line" {
		t.Errorf("reason = %q", a.Value.String())
	}
	if a := ReplaceAttr(nil, slog.Int("count", 3)); a.Value.Int64() != 3 {
		t.Errorf("non-string kept: %v", a.Value)
	}
}
