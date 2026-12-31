package devkeys

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	authapp "github.com/fumikun/hr/libs/go/rp/auth/app"
)

// 生成した JWK Set の kid は、KOS が署名に使う秘密鍵（PEM から読んだもの）の kid と一致する。
func TestEnsureWritesKeysAndMatchingKID(t *testing.T) {
	dir := t.TempDir()
	written, err := Ensure(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(written) != 2*len(Pairs) {
		t.Fatalf("written = %v, want 4 files", written)
	}
	for _, base := range Pairs {
		raw, err := os.ReadFile(filepath.Join(dir, base+".pem"))
		if err != nil {
			t.Fatal(err)
		}
		key, err := ParsePEM(raw)
		if err != nil {
			t.Fatal(err)
		}
		jwksRaw, err := os.ReadFile(filepath.Join(dir, base+".jwks.json"))
		if err != nil {
			t.Fatal(err)
		}
		var set struct {
			Keys []struct {
				Kid, Kty, Crv, Alg, Use, X, Y string
			} `json:"keys"`
		}
		if err := json.Unmarshal(jwksRaw, &set); err != nil {
			t.Fatal(err)
		}
		if len(set.Keys) != 1 {
			t.Fatalf("%s: keys = %d, want 1", base, len(set.Keys))
		}
		k := set.Keys[0]
		if k.Kid != authapp.KeyID(key) {
			t.Fatalf("%s: kid = %q, KOS computes %q", base, k.Kid, authapp.KeyID(key))
		}
		if k.Kty != "EC" || k.Crv != "P-256" || k.Alg != "ES256" || k.Use != "sig" {
			t.Fatalf("%s: unexpected JWK fields %+v", base, k)
		}
		if len(k.X) != 43 || len(k.Y) != 43 {
			t.Fatalf("%s: x/y must be 32 bytes base64url (43 chars): %d, %d", base, len(k.X), len(k.Y))
		}
	}
}

// 既にあるものは作り直さない（2回目は何も書かず、鍵も変わらない）。
func TestEnsureIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	if _, err := Ensure(dir); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(dir, "system-rp.pem"))
	if err != nil {
		t.Fatal(err)
	}
	written, err := Ensure(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(written) != 0 {
		t.Fatalf("second run wrote %v", written)
	}
	after, err := os.ReadFile(filepath.Join(dir, "system-rp.pem"))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("private key was regenerated")
	}
}

// 秘密鍵はあるが JWK Set がないときは、鍵を変えずに JWK Set だけ作る。
func TestEnsureRebuildsMissingJWKSFromExistingKey(t *testing.T) {
	dir := t.TempDir()
	if _, err := Ensure(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "system-service.jwks.json")); err != nil {
		t.Fatal(err)
	}
	written, err := Ensure(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(written) != 1 || written[0] != "system-service.jwks.json" {
		t.Fatalf("written = %v", written)
	}
}
