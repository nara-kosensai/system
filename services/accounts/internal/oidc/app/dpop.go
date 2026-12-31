package app

import (
	"context"
	"crypto"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/google/uuid"
	"github.com/zitadel/oidc/v3/pkg/oidc"
)

// DPoP（RFC 9449。06-FR-14）。証明の型・鍵・時刻・jti を検査し、鍵の thumbprint（jkt）を返す。
const (
	dpopJWT     = "dpop+jwt"
	dpopMaxAge  = 60 * time.Second // iat の古さの上限（jti も同じ長さだけ覚える）
	dpopSkew    = 5 * time.Second  // iat が未来にずれてよい長さ
	dpopMaxJTI  = 256
	dpopErrType = "invalid_dpop_proof"
)

// DPoPAlgs は証明に使ってよい署名のアルゴリズム（06-FR-14）。
var DPoPAlgs = []jose.SignatureAlgorithm{jose.ES256, jose.RS256, jose.PS256}

// DPoPAlgNames は Discovery に出す値（DPoPAlgs の名前）。
var DPoPAlgNames = []string{"ES256", "RS256", "PS256"}

// dpopError は証明の失敗（RFC 9449 の invalid_dpop_proof）。
func dpopError(desc string) error {
	return &oidc.Error{ErrorType: dpopErrType, Description: desc}
}

// dpopClaims は証明の中身（必要なものだけ）。
type dpopClaims struct {
	JTI string `json:"jti"`
	HTM string `json:"htm"`
	HTU string `json:"htu"`
	IAT *int64 `json:"iat"`
	ATH string `json:"ath"`
}

// VerifyDPoP は証明（DPoP ヘッダの値）を検査し、鍵の thumbprint を返す。
// method と htu は今の要求のもの。accessToken を渡すと、ath（そのトークンの SHA-256）も検査する（資源の口）。
// 証明の jti は覚える（同じ証明の再使用を拒む）。検査に通ったものだけ覚える。
func (s *Service) VerifyDPoP(ctx context.Context, proof, method, htu, accessToken string) (string, error) {
	if proof == "" {
		return "", dpopError("DPoP proof is required")
	}
	obj, err := jose.ParseSigned(proof, DPoPAlgs)
	if err != nil || len(obj.Signatures) != 1 {
		return "", dpopError("DPoP proof is malformed")
	}
	h := obj.Signatures[0].Header
	if typ, _ := h.ExtraHeaders[jose.HeaderKey("typ")].(string); typ != dpopJWT {
		return "", dpopError("DPoP proof typ must be dpop+jwt")
	}
	jwk := h.JSONWebKey
	if jwk == nil || !jwk.Valid() || !jwk.IsPublic() {
		return "", dpopError("DPoP proof must carry a public key in the jwk header")
	}
	payload, err := obj.Verify(jwk.Key)
	if err != nil {
		return "", dpopError("DPoP proof signature is invalid")
	}
	var c dpopClaims
	if err := json.Unmarshal(payload, &c); err != nil {
		return "", dpopError("DPoP proof claims are malformed")
	}
	if c.JTI == "" || len(c.JTI) > dpopMaxJTI {
		return "", dpopError("DPoP proof jti is missing or too long")
	}
	if c.HTM != method {
		return "", dpopError("DPoP proof htm does not match the request method")
	}
	if c.HTU != htu {
		return "", dpopError("DPoP proof htu does not match the request URL")
	}
	now := s.now()
	if c.IAT == nil {
		return "", dpopError("DPoP proof iat is missing")
	}
	iat := time.Unix(*c.IAT, 0)
	if now.Sub(iat) > dpopMaxAge || iat.Sub(now) > dpopSkew {
		return "", dpopError("DPoP proof iat is outside the accepted window")
	}
	if accessToken != "" {
		sum := sha256.Sum256([]byte(accessToken))
		if c.ATH != b64(sum[:]) {
			return "", dpopError("DPoP proof ath does not match the access token")
		}
	}
	fresh, err := s.Store.RecordDPoPJTI(ctx, c.JTI, now)
	if err != nil {
		return "", err
	}
	if !fresh {
		return "", dpopError("DPoP proof has already been used")
	}
	thumb, err := jwk.Thumbprint(crypto.SHA256)
	if err != nil {
		return "", dpopError("DPoP proof key cannot be used")
	}
	return b64(thumb), nil
}

// BoundJKT はアクセストークン（JWT）の jti から、束縛の鍵（cnf.jkt）を読む。見つからなければ found は false。
// 署名は確かめない（確かめるのは後の検査。ここでは Bearer と DPoP のどちらで扱うかを決めるだけ）。
func (s *Service) BoundJKT(ctx context.Context, accessToken string) (jkt string, found bool, err error) {
	parts := strings.Split(accessToken, ".")
	if len(parts) != 3 {
		return "", false, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", false, nil
	}
	var c struct {
		JTI string `json:"jti"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return "", false, nil
	}
	jti, err := uuid.Parse(c.JTI)
	if err != nil {
		return "", false, nil
	}
	t, err := s.Store.Token(ctx, jti)
	if errors.Is(err, ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return t.JKT, true, nil
}
