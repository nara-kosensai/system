package app

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
)

// KeyID は KOS の秘密鍵の kid（Kosensai ID に登録する公開鍵の識別子）。
// 公開鍵の SPKI（DER）の SHA-256 の先頭 6 バイトを16進にし、"hr-" を付ける。
// 登録（JWK Set の kid）と、KOS が署名に使う kid は、この関数だけで決める（開発用の鍵の作成も同じ）。
func KeyID(k *ecdsa.PrivateKey) string {
	if k == nil {
		return ""
	}
	der, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	sum := sha256.Sum256(der)
	return fmt.Sprintf("hr-%x", sum[:6])
}

// ParseES256PEM は PEM の秘密鍵（PKCS#8 か SEC1）を読む。空なら鍵なし（RP は使えない）。
func ParseES256PEM(s string) (*ecdsa.PrivateKey, error) {
	if s == "" {
		return nil, nil
	}
	blk, _ := pem.Decode([]byte(s))
	if blk == nil {
		return nil, errors.New("not a PEM block")
	}
	if k, err := x509.ParsePKCS8PrivateKey(blk.Bytes); err == nil {
		ek, ok := k.(*ecdsa.PrivateKey)
		if !ok || ek.Curve.Params().Name != "P-256" {
			return nil, errors.New("must be an ES256 (P-256) key")
		}
		return ek, nil
	}
	ek, err := x509.ParseECPrivateKey(blk.Bytes)
	if err != nil {
		return nil, err
	}
	if ek.Curve.Params().Name != "P-256" {
		return nil, errors.New("must be an ES256 (P-256) key")
	}
	return ek, nil
}
