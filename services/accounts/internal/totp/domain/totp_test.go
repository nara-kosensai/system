package domain

import (
	"strings"
	"testing"
	"time"
)

// RFC 6238 の付録 B（SHA-1・8桁の値の下位6桁）。シークレットは ASCII の "12345678901234567890"。
var rfcSecret = []byte("12345678901234567890")

func TestCodeMatchesRFC6238(t *testing.T) {
	cases := map[int64]string{
		59:         "287082", // 94287082 の下6桁
		1111111109: "081804", // 07081804
		1234567890: "005924", // 89005924
	}
	for sec, want := range cases {
		if got := Code(rfcSecret, Step(time.Unix(sec, 0))); got != want {
			t.Errorf("t=%d: %s, want %s", sec, got, want)
		}
	}
}

func TestVerifySkewAndReplay(t *testing.T) {
	now := time.Unix(1234567890, 0)
	cur := Step(now)
	prev := Code(rfcSecret, cur-1)
	next := Code(rfcSecret, cur+1)
	far := Code(rfcSecret, cur+2)

	if s, err := Verify(rfcSecret, prev, now, nil); err != nil || s != cur-1 {
		t.Errorf("前の1ステップは通るはず: %d %v", s, err)
	}
	if _, err := Verify(rfcSecret, next, now, nil); err != nil {
		t.Errorf("次の1ステップは通るはず: %v", err)
	}
	if _, err := Verify(rfcSecret, far, now, nil); err != ErrInvalidCode {
		t.Errorf("2ステップずれは拒否のはず: %v", err)
	}
	// 05-FR-05: 受け付けたステップ以下は再利用できない
	last := cur
	cc := Code(rfcSecret, cur)
	if _, err := Verify(rfcSecret, cc, now, &last); err != ErrReplayed {
		t.Errorf("同じステップの再利用は拒否のはず: %v", err)
	}
	if _, err := Verify(rfcSecret, prev, now, &last); err != ErrReplayed {
		t.Errorf("古いステップの再利用は拒否のはず: %v", err)
	}
	if _, err := Verify(rfcSecret, "12345", now, nil); err != ErrInvalidCode {
		t.Errorf("桁数の違いは拒否のはず: %v", err)
	}
}

func TestBase32AndURI(t *testing.T) {
	s := Base32([]byte("foobar"))
	if s != "MZXW 6YTB OI" {
		t.Errorf("Base32 = %q", s)
	}
	u := OTPAuthURI([]byte("foobar"), "alice")
	for _, want := range []string{"otpauth://totp/", "secret=MZXW6YTBOI", "issuer=", "digits=6", "period=30"} {
		if !strings.Contains(u, want) {
			t.Errorf("%s に %s がない", u, want)
		}
	}
}

func TestRecoveryCode(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		c, err := NewRecoveryCode()
		if err != nil {
			t.Fatal(err)
		}
		if len(c) != 9 || c[4] != '-' || strings.ContainsAny(c, "0o1il") {
			t.Fatalf("形式が違う: %s", c)
		}
		seen[c] = true
	}
	if len(seen) < 199 {
		t.Errorf("衝突が多すぎる: %d", len(seen))
	}
	if string(HashRecoveryCode(" ABCD-efgh ")) != string(HashRecoveryCode("abcd-efgh")) {
		t.Error("入力の正規化が効いていない")
	}
}

func TestSecretLength(t *testing.T) {
	s, err := NewSecret()
	if err != nil || len(s) != 20 {
		t.Fatalf("%d %v", len(s), err)
	}
}
