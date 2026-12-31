package app

import (
	"encoding/json"
	"errors"

	"github.com/go-jose/go-jose/v4"

	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
)

// clientAssertionAlgs は private_key_jwt で許す署名の方式（06-FR-08。HMAC は許さない）。
var clientAssertionAlgs = []jose.SignatureAlgorithm{jose.ES256, jose.RS256, jose.PS256}

// validateClientInput は登録の内容を確かめる（domain の規則に、JWKS の検査を足す）。
func validateClientInput(in ClientInput) error {
	if err := domain.ValidateInput(in); err != nil {
		return err
	}
	if in.Kind == domain.KindConfidential && in.AuthMethod == domain.AuthMethodJWT {
		return validateJWKS(in.JWKS)
	}
	return nil
}

// validateJWKS は private_key_jwt の公開鍵の集まりを確かめる。秘密鍵が混じっていたら拒む（06-FR-51）。
// jwks_uri は未対応（取りに行かない。登録に直接書く）。
func validateJWKS(raw json.RawMessage) error {
	var set jose.JSONWebKeySet
	if err := json.Unmarshal(raw, &set); err != nil {
		return errors.Join(domain.ErrInvalidClient, errors.New("jwks must be a JSON Web Key Set"))
	}
	if len(set.Keys) == 0 {
		return errors.Join(domain.ErrInvalidClient, errors.New("jwks has no keys"))
	}
	for _, k := range set.Keys {
		if k.Key == nil || !k.IsPublic() {
			return errors.Join(domain.ErrInvalidClient, errors.New("jwks must contain only public keys"))
		}
		if k.Algorithm != "" && !containsAlg(k.Algorithm) {
			return errors.Join(domain.ErrInvalidClient, errors.New("jwks key algorithm is not supported: "+k.Algorithm))
		}
	}
	return nil
}

func containsAlg(a string) bool {
	for _, x := range clientAssertionAlgs {
		if string(x) == a {
			return true
		}
	}
	return false
}
