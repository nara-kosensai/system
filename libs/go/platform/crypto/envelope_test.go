package crypto

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func k(b byte) string { return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32)) }

func TestSealOpenAndRotation(t *testing.T) {
	ctx := context.Background()
	old, err := ParseKeyring(map[string]string{"totp": "k1:" + k(1)})
	if err != nil {
		t.Fatal(err)
	}
	ct, err := old.Seal(ctx, PurposeTOTP, []byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ct, []byte("secret")) {
		t.Fatal("平文が暗号文に残っている")
	}
	// 新しい鍵を先頭に足しても、古い暗号文は読め、新しい暗号文は新しい鍵で封じられる
	rotated, _ := ParseKeyring(map[string]string{"totp": "k2:" + k(2) + ",k1:" + k(1)})
	pt, err := rotated.Open(ctx, PurposeTOTP, ct)
	if err != nil || string(pt) != "secret" {
		t.Fatalf("got %q %v", pt, err)
	}
	ct2, _ := rotated.Seal(ctx, PurposeTOTP, []byte("x"))
	if id, _ := KeyID(ct2); id != "k2" {
		t.Fatalf("kid = %s", id)
	}
}

func TestPurposeIsolationAndTamper(t *testing.T) {
	ctx := context.Background()
	kr, _ := ParseKeyring(map[string]string{"totp": "k1:" + k(1), "files": "k1:" + k(1)})
	ct, _ := kr.Seal(ctx, PurposeTOTP, []byte("secret"))
	if _, err := kr.Open(ctx, PurposeFiles, ct); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("別の用途で開けてしまう: %v", err)
	}
	ct[len(ct)-1] ^= 1
	if _, err := kr.Open(ctx, PurposeTOTP, ct); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("改ざんを検知できない: %v", err)
	}
	if _, err := kr.Open(ctx, PurposeTOTP, []byte{1}); !errors.Is(err, ErrMalformed) {
		t.Fatal(err)
	}
	if _, err := kr.Seal(ctx, PurposeSensitive, nil); !errors.Is(err, ErrNoKey) {
		t.Fatal(err)
	}
}

func TestParseKeyringRejects(t *testing.T) {
	for _, s := range []string{"nokid", "k1:short", "k1:" + k(1) + ",k1:" + k(2), ":" + k(1), strings.Repeat("a", 65) + ":" + k(1)} {
		if _, err := ParseKeyring(map[string]string{"totp": s}); err == nil {
			t.Errorf("%q を受け付けた", s)
		}
	}
}
