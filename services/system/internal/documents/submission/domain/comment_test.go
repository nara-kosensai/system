package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckComment(t *testing.T) {
	if err := CheckComment("金額を直してください", "/fee"); err != nil {
		t.Fatalf("正しいコメントを拒んだ: %v", err)
	}
	if err := CheckComment("全体への意見", ""); err != nil {
		t.Fatalf("全体へのコメントを拒んだ: %v", err)
	}
	if err := CheckComment("  ", "/fee"); !errors.Is(err, ErrCommentInvalid) {
		t.Fatalf("空の本文を通した: %v", err)
	}
	if err := CheckComment(strings.Repeat("あ", MaxCommentLength+1), ""); !errors.Is(err, ErrCommentInvalid) {
		t.Fatalf("長すぎる本文を通した: %v", err)
	}
	if err := CheckComment("x", "fee"); !errors.Is(err, ErrCommentInvalid) {
		t.Fatalf("JSON Pointer でない場所を通した: %v", err)
	}
}
