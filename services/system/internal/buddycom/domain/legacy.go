package domain

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
)

// 旧 Hono（server/src/buddycom/crypto.ts）の暗号文の形。AES-256-GCM。
// 保存形式は IV(12) + 認証タグ(16) + 暗号文。学籍番号を認証データに含むので、別の人の行に差し替えても復号できない。
// 新しく書く分は crypto.Envelope（用途 buddycom）に移したので、ここは旧い暗号文を読む（と、テストで作る）ためだけに使う。

const (
	legacyIVBytes  = 12
	legacyTagBytes = 16
)

// ErrLegacyCiphertext は旧い形として読めない暗号文（短すぎる）。
var ErrLegacyCiphertext = errors.New("buddycom: invalid legacy ciphertext")

// ParseLegacyKey は旧い環境変数の鍵（base64 の32バイト）を読む。不正なら nil。
func ParseLegacyKey(raw string) []byte {
	if raw == "" {
		return nil
	}
	k, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(k) != 32 {
		return nil
	}
	return k
}

// EncryptLegacy は旧い形で暗号化する（テストと、旧い形の暗号文を作る検証のため）。rnd が nil なら crypto/rand。
func EncryptLegacy(key []byte, studentNo, plain string, rnd io.Reader) ([]byte, error) {
	if rnd == nil {
		rnd = rand.Reader
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCMWithNonceSize(block, legacyIVBytes)
	if err != nil {
		return nil, err
	}
	iv := make([]byte, legacyIVBytes)
	if _, err := io.ReadFull(rnd, iv); err != nil {
		return nil, err
	}
	sealed := gcm.Seal(nil, iv, []byte(plain), []byte(studentNo))
	body, tag := sealed[:len(sealed)-legacyTagBytes], sealed[len(sealed)-legacyTagBytes:]
	out := make([]byte, 0, len(sealed)+legacyIVBytes)
	out = append(out, iv...)
	out = append(out, tag...)
	return append(out, body...), nil
}

// DecryptLegacy は旧い形の暗号文を開く。鍵が違う・学籍番号が違う・壊れているときはエラー。
func DecryptLegacy(key []byte, studentNo string, data []byte) (string, error) {
	if len(data) < legacyIVBytes+legacyTagBytes {
		return "", ErrLegacyCiphertext
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCMWithNonceSize(block, legacyIVBytes)
	if err != nil {
		return "", err
	}
	iv := data[:legacyIVBytes]
	tag := data[legacyIVBytes : legacyIVBytes+legacyTagBytes]
	body := data[legacyIVBytes+legacyTagBytes:]
	joined := make([]byte, 0, len(body)+len(tag))
	joined = append(joined, body...)
	joined = append(joined, tag...)
	plain, err := gcm.Open(nil, iv, joined, []byte(studentNo))
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
