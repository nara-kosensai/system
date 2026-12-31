// Package webauthntest はテスト用のソフトウェアの認証器（パスキー）。
// attestation は none、鍵は ES256（P-256）、UV を常に立てる。
package webauthntest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"

	"github.com/go-webauthn/webauthn/protocol/webauthncbor"
)

var b64 = base64.RawURLEncoding

// Authenticator は1つのパスキーを持つ認証器。
type Authenticator struct {
	Origin     string
	RPID       string
	CredID     []byte
	UserHandle []byte
	Key        *ecdsa.PrivateKey
	SignCount  uint32
	// BackupEligible は同期されるパスキー（iCloud キーチェーンなど）の振る舞い
	BackupEligible bool
}

// New は origin・RP ID の認証器を作る。
func New(origin, rpID string) *Authenticator {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	id := make([]byte, 32)
	_, _ = rand.Read(id)
	return &Authenticator{Origin: origin, RPID: rpID, CredID: id, Key: k, SignCount: 1}
}

func (a *Authenticator) flags(attested bool) byte {
	f := byte(0x01 | 0x04) // UP | UV
	if a.BackupEligible {
		f |= 0x08 | 0x10 // BE | BS
	}
	if attested {
		f |= 0x40 // AT
	}
	return f
}

func (a *Authenticator) authData(attested bool) []byte {
	h := sha256.Sum256([]byte(a.RPID))
	out := append([]byte{}, h[:]...)
	out = append(out, a.flags(attested))
	out = binary.BigEndian.AppendUint32(out, a.SignCount)
	if attested {
		out = append(out, make([]byte, 16)...)                          // AAGUID（none）
		out = binary.BigEndian.AppendUint16(out, uint16(len(a.CredID))) // #nosec G115 -- テスト用の認証器。資格情報の id は 65535 バイト以下で作る
		out = append(out, a.CredID...)
		x := a.Key.PublicKey.X.FillBytes(make([]byte, 32))
		y := a.Key.PublicKey.Y.FillBytes(make([]byte, 32))
		cose, _ := webauthncbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: x, -3: y})
		out = append(out, cose...)
	}
	return out
}

func clientData(typ, challenge, origin string) []byte {
	b, _ := json.Marshal(map[string]any{"type": typ, "challenge": challenge, "origin": origin, "crossOrigin": false})
	return b
}

// challengeOf は navigator.credentials に渡すオプション（{publicKey: {...}}）からチャレンジと user.id を取り出す。
func challengeOf(opts map[string]any) (challenge string, userID string, err error) {
	pk, ok := opts["publicKey"].(map[string]any)
	if !ok {
		return "", "", fmt.Errorf("webauthntest: no publicKey")
	}
	challenge, _ = pk["challenge"].(string)
	if u, ok := pk["user"].(map[string]any); ok {
		userID, _ = u["id"].(string)
	}
	return challenge, userID, nil
}

// Create は登録のオプションに応える（PublicKeyCredential.toJSON の形）。
func (a *Authenticator) Create(opts map[string]any) (map[string]any, error) {
	ch, uid, err := challengeOf(opts)
	if err != nil {
		return nil, err
	}
	a.UserHandle, err = b64.DecodeString(uid)
	if err != nil {
		return nil, err
	}
	att, err := webauthncbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": a.authData(true)})
	if err != nil {
		return nil, err
	}
	id := b64.EncodeToString(a.CredID)
	return map[string]any{
		"id": id, "rawId": id, "type": "public-key", "authenticatorAttachment": "platform", "clientExtensionResults": map[string]any{},
		"response": map[string]any{
			"clientDataJSON":    b64.EncodeToString(clientData("webauthn.create", ch, a.Origin)),
			"attestationObject": b64.EncodeToString(att),
			"transports":        []string{"internal", "hybrid"},
		},
	}, nil
}

// Get はログイン（または再認証）のオプションに応える。signCount を1つ進める。
func (a *Authenticator) Get(opts map[string]any) (map[string]any, error) {
	ch, _, err := challengeOf(opts)
	if err != nil {
		return nil, err
	}
	a.SignCount++
	return a.Assert(ch, a.Origin)
}

// Assert は任意のチャレンジ・オリジンで署名する（不正な応答の試験用）。
func (a *Authenticator) Assert(challenge, origin string) (map[string]any, error) {
	ad := a.authData(false)
	cd := clientData("webauthn.get", challenge, origin)
	h := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte{}, ad...), h[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, a.Key, digest[:])
	if err != nil {
		return nil, err
	}
	id := b64.EncodeToString(a.CredID)
	return map[string]any{
		"id": id, "rawId": id, "type": "public-key", "authenticatorAttachment": "platform", "clientExtensionResults": map[string]any{},
		"response": map[string]any{
			"clientDataJSON":    b64.EncodeToString(cd),
			"authenticatorData": b64.EncodeToString(ad),
			"signature":         b64.EncodeToString(sig),
			"userHandle":        b64.EncodeToString(a.UserHandle),
		},
	}, nil
}

// ToMap は任意の値を JSON の map にする（オプションの型を揃える）。
func ToMap(v any) map[string]any {
	b, _ := json.Marshal(v)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

// JSON は map を JSON にする。
func JSON(m map[string]any) []byte {
	b, _ := json.Marshal(m)
	return b
}
