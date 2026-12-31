package app

import (
	"errors"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"
)

// SignupTicketTTL は登録チケットの有効期間（exp。Kosensai ID は今から15分以内を求める）。
const SignupTicketTTL = 10 * time.Minute

// SignupTicket は登録チケットを作る（KOS の招待 invite を、PAR の要求に signup_ticket として付ける JWT。KOS との契約 4）。
// PAR を送るクライアント（KOS の RP）の鍵で署名する。iss = sub = RP のクライアント id、aud = 発行者（ACCOUNTS_ISSUER）、
// jti は一度だけ使う値、invite = 招待の id。Kosensai ID は、このクライアントの鍵で検査する。
func (o *OP) SignupTicket(invite string, now time.Time) (string, error) {
	if o.cfg.Key == nil {
		return "", errors.New("auth: SYSTEM_OIDC_KEY is not set (the signup ticket cannot be signed)")
	}
	if invite == "" || len(invite) > 200 {
		return "", errors.New("auth: invalid signup invite id")
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: &jose.JSONWebKey{Key: o.cfg.Key, KeyID: o.cfg.KeyID}}, nil)
	if err != nil {
		return "", err
	}
	claims := struct {
		jwt.Claims
		Invite string `json:"invite"`
	}{
		Claims: jwt.Claims{Issuer: o.cfg.ClientID, Subject: o.cfg.ClientID, Audience: jwt.Audience{o.cfg.Issuer},
			IssuedAt: jwt.NewNumericDate(now), Expiry: jwt.NewNumericDate(now.Add(SignupTicketTTL)), ID: uuid.NewString()},
		Invite: invite,
	}
	return jwt.Signed(signer).Claims(claims).Serialize()
}
