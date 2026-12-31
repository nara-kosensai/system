package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckItem(t *testing.T) {
	if err := CheckItem(KindTodo, "誓約書を出してください", "締切は明日", 1); err != nil {
		t.Fatalf("正しい項目を通さない: %v", err)
	}
	if err := CheckItem("alert", "x", "", 0); !errors.Is(err, ErrInvalidItem) {
		t.Fatalf("種類の違いを通した: %v", err)
	}
	if err := CheckItem(KindNotice, "", "", 0); !errors.Is(err, ErrInvalidItem) {
		t.Fatalf("題名なしを通した: %v", err)
	}
	if err := CheckItem(KindNotice, "x", strings.Repeat("あ", 501), 0); !errors.Is(err, ErrInvalidItem) {
		t.Fatalf("長い本文を通した: %v", err)
	}
}
