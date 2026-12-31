package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckStage(t *testing.T) {
	if d, err := CheckStage("officer", "one", 0); err != nil || d != DefaultStageDays {
		t.Fatalf("既定の期限: %d %v", d, err)
	}
	// 役割は審査の担当の key。存在は外部キー（pg）で確かめるので、ここでは空と長すぎるものだけを拒む
	if _, err := CheckStage("", "one", 3); !errors.Is(err, ErrStageInvalid) {
		t.Fatalf("空の役割を通した: %v", err)
	}
	if _, err := CheckStage(strings.Repeat("x", 65), "one", 3); !errors.Is(err, ErrStageInvalid) {
		t.Fatalf("長すぎる役割を通した: %v", err)
	}
	if _, err := CheckStage("9b1f0c2e-6d3a-4f57-8a1e-2c7d5e8f9a10", "one", 3); err != nil {
		t.Fatalf("uuid の役割を拒んだ: %v", err)
	}
	if _, err := CheckStage("officer", "most", 3); !errors.Is(err, ErrStageInvalid) {
		t.Fatalf("通過条件の違いを通した: %v", err)
	}
	if _, err := CheckStage("supervising_teacher", "all", -1); !errors.Is(err, ErrStageInvalid) {
		t.Fatalf("1営業日より短い期限を通した: %v", err)
	}
	// 担当教員も、ほかの担当と同じく1営業日から
	if d, err := CheckStage("supervising_teacher", "all", 1); err != nil || d != 1 {
		t.Fatalf("担当教員の期限: %d %v", d, err)
	}
}
