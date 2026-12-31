// Package devkeys は開発用の KOS の RP の鍵を作る（KOS の秘密鍵と、Kosensai ID に登録する JWK Set）。
// 本番の鍵は運用で作る（services/accounts/README.md の「初回の準備」）。ここで作るのは、ローカルの開発だけに使う。
package devkeys

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"os"

	authapp "github.com/fumikun/hr/libs/go/rp/auth/app"
)

// Pairs は開発用の鍵の組（ファイル名の元）。KOS の login の RP（system-rp）・KOS から accounts の内部 API を呼ぶ service（system-service）・POS の RP（pos-rp）。
var Pairs = []string{"system-rp", "system-service", "pos-rp"}

// Ensure は dir に、鍵の組ごとに秘密鍵（PEM・PKCS#8）と JWK Set（公開鍵）を作る。
// 既にあるものは作り直さない（秘密鍵があって JWK Set がなければ、秘密鍵から JWK Set だけ作る）。
// 戻り値は作ったファイルの名前（何も作らなければ空）。ファイルは dir の中だけを開く（os.Root）。
func Ensure(dir string) ([]string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var written []string
	for _, base := range Pairs {
		pemName := base + ".pem"
		jwksName := base + ".jwks.json"
		var key *ecdsa.PrivateKey
		raw, err := root.ReadFile(pemName)
		switch {
		case err == nil:
			key, err = ParsePEM(raw)
			if err != nil {
				return written, fmt.Errorf("%s: %w（消して作り直してください）", pemName, err)
			}
		case errors.Is(err, fs.ErrNotExist):
			k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			if err != nil {
				return written, err
			}
			der, err := x509.MarshalPKCS8PrivateKey(k)
			if err != nil {
				return written, err
			}
			if err := writeFile(root, pemName, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})); err != nil {
				return written, err
			}
			key = k
			written = append(written, pemName)
		default:
			return written, err
		}
		if _, err := root.Stat(jwksName); err == nil {
			continue
		}
		jwks, err := JWKSJSON(key)
		if err != nil {
			return written, err
		}
		if err := writeFile(root, jwksName, jwks); err != nil {
			return written, err
		}
		written = append(written, jwksName)
	}
	return written, nil
}

// ParsePEM は PKCS#8 の PEM の P-256 の秘密鍵を読む。
func ParsePEM(raw []byte) (*ecdsa.PrivateKey, error) {
	blk, _ := pem.Decode(raw)
	if blk == nil {
		return nil, errors.New("not a PEM block")
	}
	k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	if err != nil {
		return nil, err
	}
	ek, ok := k.(*ecdsa.PrivateKey)
	if !ok || ek.Curve != elliptic.P256() {
		return nil, errors.New("must be a P-256 (ES256) key")
	}
	return ek, nil
}

// JWKSJSON は秘密鍵の公開鍵だけを、kid つきの JWK Set（{"keys":[…]}）にする。kid は authapp.KeyID（KOS が署名に使うものと同じ）。
func JWKSJSON(k *ecdsa.PrivateKey) ([]byte, error) {
	x := make([]byte, 32)
	y := make([]byte, 32)
	k.X.FillBytes(x)
	k.Y.FillBytes(y)
	set := map[string]any{"keys": []map[string]string{{
		"kty": "EC", "crv": "P-256", "alg": "ES256", "use": "sig", "kid": authapp.KeyID(k),
		"x": base64.RawURLEncoding.EncodeToString(x), "y": base64.RawURLEncoding.EncodeToString(y),
	}}}
	return json.MarshalIndent(set, "", "  ")
}

// writeFile は dir の中に、秘密を含むファイルを 0600 で書く（既存のファイルの権限も揃える）。
func writeFile(root *os.Root, name string, b []byte) error {
	if err := root.WriteFile(name, b, 0o600); err != nil {
		return err
	}
	return root.Chmod(name, 0o600)
}
