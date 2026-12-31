package shortcode

import (
	"bytes"
	"strings"
	"testing"
)

func TestNewUsesReadableLetters(t *testing.T) {
	for _, n := range []int{6, 8} {
		c, err := New(n)
		if err != nil || len(c) != n {
			t.Fatalf("New(%d) = %q %v", n, c, err)
		}
		if strings.ContainsAny(c, "01OIL") || Normalize(c) != c {
			t.Fatalf("読み間違えやすい文字か、そろえると変わる文字がある: %q", c)
		}
	}
}

func TestNormalizeAcceptsHandInput(t *testing.T) {
	for _, in := range []string{"AB2CD3", "ab2cd3", " ab2-cd3 ", "ＡＢ２ＣＤ３", "ａｂ２　ｃｄ３", "AB2ーCD3"} {
		if got := Normalize(in); got != "AB2CD3" {
			t.Errorf("Normalize(%q) = %q", in, got)
		}
		if !bytes.Equal(Hash(in), Hash("AB2CD3")) {
			t.Errorf("Hash(%q) が違う", in)
		}
	}
	if bytes.Equal(Hash("AB2CD3"), Hash("AB2CD4")) {
		t.Error("違うコードのハッシュが同じ")
	}
}
