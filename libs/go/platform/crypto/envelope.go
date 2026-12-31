// Package crypto はエンベロープ暗号化を提供する（01-FR-18）。
//
// データごとにデータ鍵（DEK、AES-256-GCM）を作って本文を暗号化し、DEK を用途ごとの主鍵（KEK）で包む。
// 主鍵は鍵 ID 付きで複数を同時に持てるため、新しい鍵を先頭に足すだけで更新でき、古い暗号文も読める。
// 用途（Purpose）を追加認証データに入れるので、ある用途の暗号文を別の用途で開くことはできない。
package crypto

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

// Purpose は主鍵の用途。
type Purpose string

const (
	PurposeBuddycom  Purpose = "buddycom"
	PurposeTOTP      Purpose = "totp"
	PurposeSensitive Purpose = "sensitive"
	PurposeFiles     Purpose = "files"
	PurposeSAML      Purpose = "saml" // SAML の IdP の署名鍵（SPEC-08 08-FR-40）
	PurposeOIDC      Purpose = "oidc" // OpenID Connect の Provider の署名鍵・一度だけの秘密（SPEC-06 06-FR-52・53）
)

// Envelope は用途ごとの主鍵でデータを封じる・開く。
type Envelope interface {
	Seal(ctx context.Context, purpose Purpose, plaintext []byte) ([]byte, error)
	Open(ctx context.Context, purpose Purpose, sealed []byte) ([]byte, error)
}

var (
	ErrNoKey     = errors.New("crypto: no master key for this purpose")
	ErrMalformed = errors.New("crypto: malformed ciphertext")
	ErrDecrypt   = errors.New("crypto: cannot decrypt")
)

const formatV1 = 1

type key struct {
	id   string
	aead cipher.AEAD
}

// Keyring は用途ごとの主鍵の束。各用途の先頭の鍵で封じ、鍵 ID で開く鍵を選ぶ。
type Keyring struct{ keys map[Purpose][]key }

// ParseKeyring は用途 → "kid:base64(32バイト),kid:..." を読む。先頭が現役の鍵。
func ParseKeyring(spec map[string]string) (*Keyring, error) {
	kr := &Keyring{keys: map[Purpose][]key{}}
	for p, s := range spec {
		seen := map[string]bool{}
		for _, part := range strings.Split(s, ",") {
			id, b64, ok := strings.Cut(strings.TrimSpace(part), ":")
			if !ok || id == "" || len(id) > 64 {
				return nil, fmt.Errorf("crypto: %s key must be in the form kid:base64", p)
			}
			if seen[id] {
				return nil, fmt.Errorf("crypto: %s key ID %q is duplicated", p, id)
			}
			seen[id] = true
			raw, err := base64.StdEncoding.DecodeString(b64)
			if err != nil || len(raw) != 32 {
				return nil, fmt.Errorf("crypto: %s key %q must be 32 bytes encoded in base64", p, id)
			}
			a, err := newAEAD(raw)
			if err != nil {
				return nil, err
			}
			kr.keys[Purpose(p)] = append(kr.keys[Purpose(p)], key{id: id, aead: a})
		}
	}
	return kr, nil
}

// Has はその用途の主鍵があるかを返す（ない機能は登録しない。01-FR-04）。
func (k *Keyring) Has(p Purpose) bool { return len(k.keys[p]) > 0 }

// Seal の出力: ver(1) | kidLen(1) | kid | wrapLen(2) | wrap(nonce|DEK の暗号文) | nonce | 本文の暗号文
func (k *Keyring) Seal(_ context.Context, p Purpose, plaintext []byte) ([]byte, error) {
	ks := k.keys[p]
	if len(ks) == 0 {
		return nil, ErrNoKey
	}
	kek := ks[0]
	dek := make([]byte, 32)
	if _, err := rand.Read(dek); err != nil {
		return nil, err
	}
	aad := []byte(p)
	wrap, err := seal(kek.aead, dek, append(aad, kek.id...))
	if err != nil {
		return nil, err
	}
	dekAEAD, err := newAEAD(dek)
	if err != nil {
		return nil, err
	}
	body, err := seal(dekAEAD, plaintext, aad)
	if err != nil {
		return nil, err
	}
	if len(kek.id) > 255 || len(wrap) > 65535 {
		return nil, errors.New("crypto: key id or wrapped key is too long")
	}
	out := make([]byte, 0, 4+len(kek.id)+len(wrap)+len(body))
	out = append(out, formatV1, byte(len(kek.id))) // #nosec G115 -- 上で 255 以下を確かめた
	out = append(out, kek.id...)
	out = binary.BigEndian.AppendUint16(out, uint16(len(wrap))) // #nosec G115 -- 上で 65535 以下を確かめた
	out = append(out, wrap...)
	return append(out, body...), nil
}

func (k *Keyring) Open(_ context.Context, p Purpose, sealed []byte) ([]byte, error) {
	if len(sealed) < 2 || sealed[0] != formatV1 {
		return nil, ErrMalformed
	}
	n := int(sealed[1])
	if len(sealed) < 2+n+2 {
		return nil, ErrMalformed
	}
	kid := string(sealed[2 : 2+n])
	rest := sealed[2+n:]
	wl := int(binary.BigEndian.Uint16(rest))
	rest = rest[2:]
	if len(rest) < wl {
		return nil, ErrMalformed
	}
	var kek *key
	for i := range k.keys[p] {
		if k.keys[p][i].id == kid {
			kek = &k.keys[p][i]
		}
	}
	if kek == nil {
		return nil, ErrNoKey
	}
	aad := []byte(p)
	dek, err := open(kek.aead, rest[:wl], append(aad, kid...))
	if err != nil {
		return nil, ErrDecrypt
	}
	dekAEAD, err := newAEAD(dek)
	if err != nil {
		return nil, err
	}
	pt, err := open(dekAEAD, rest[wl:], aad)
	if err != nil {
		return nil, ErrDecrypt
	}
	return pt, nil
}

// KeyID は暗号文を封じた主鍵の ID を返す（鍵の更新で再暗号化が要るものを探すため）。
func KeyID(sealed []byte) (string, error) {
	if len(sealed) < 2 || sealed[0] != formatV1 || len(sealed) < 2+int(sealed[1]) {
		return "", ErrMalformed
	}
	return string(sealed[2 : 2+int(sealed[1])]), nil
}

func newAEAD(k []byte) (cipher.AEAD, error) {
	b, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

func seal(a cipher.AEAD, pt, aad []byte) ([]byte, error) {
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return a.Seal(nonce, nonce, pt, aad), nil
}

func open(a cipher.AEAD, ct, aad []byte) ([]byte, error) {
	if len(ct) < a.NonceSize() {
		return nil, ErrMalformed
	}
	return a.Open(nil, ct[:a.NonceSize()], ct[a.NonceSize():], aad)
}
