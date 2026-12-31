// Package domain は KOS が Kosensai ID（accounts）の RP として受ける、トークンの規則を持つ（KOSENSAI_ID_PLAN.md §4）。
// 標準ライブラリだけに依存する。署名の検証は app が行い、ここでは中身（クレーム）の規則だけを見る。
package domain

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

// 受けるトークンの型（JOSE の typ）と、イベントの名前
const (
	TypLogout = "logout+jwt"
	TypEvent  = "kosensai-event+jwt"
	// BackchannelEvent は Back-Channel Logout のログアウトトークンの events のキー（OpenID の仕様の値）
	BackchannelEvent = "http://schemas.openid.net/event/backchannel-logout"
	// EventPrefix はアカウントのイベントの events のキーの接頭辞（accounts の SystemEventsSubscriber と合わせる）
	EventPrefix = "urn:kosensai:event:"
	// ClockSkew は時計のずれの許容
	ClockSkew = 30 * time.Second
	// MaxLogoutTTL と MaxEventTTL は、発行から期限までの長さの上限（長すぎるトークンは拒む）
	MaxLogoutTTL = 5 * time.Minute
	MaxEventTTL  = 10 * time.Minute
)

// AccountEvents は KOS が受けるアカウントのイベントの名前（ほかの名前は拒む）
var AccountEvents = []string{"account.suspended", "account.activated", "account.dormant", "account.withdrawn", "account.updated"}

// Audience は JWT の aud（文字列か配列）。
type Audience []string

// UnmarshalJSON は aud の文字列と配列の両方を読む。
func (a *Audience) UnmarshalJSON(b []byte) error {
	var one string
	if err := json.Unmarshal(b, &one); err == nil {
		*a = Audience{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return err
	}
	*a = many
	return nil
}

// Claims は受けるトークンの共通の部分。
type Claims struct {
	Issuer   string                     `json:"iss"`
	Subject  string                     `json:"sub"`
	Audience Audience                   `json:"aud"`
	Expiry   int64                      `json:"exp"`
	IssuedAt int64                      `json:"iat"`
	JTI      string                     `json:"jti"`
	SID      string                     `json:"sid"`
	Nonce    string                     `json:"nonce"`
	Events   map[string]json.RawMessage `json:"events"`
	// Account はアカウントのイベントの写し（account.updated のメールと表示名。状態）
	Account *AccountSnapshot `json:"account,omitempty"`
}

// AccountSnapshot はアカウントの写し。Federations は連携している外部のアカウントの提供元の名前（ID は含まない）。
type AccountSnapshot struct {
	Email       string   `json:"email"`
	DisplayName string   `json:"displayName"`
	Status      string   `json:"status"`
	Federations []string `json:"federations"`
}

// ScopeFederations は連携している外部のアカウントの提供元を ID トークンに入れるスコープ（accounts の同じ名前と合わせる）
const ScopeFederations = "kosensai:federations"

// ACRAAL2 は要求の acr_values（2要素。Kosensai ID の値）
const ACRAAL2 = "aal2"

// ErrInvalidToken は受けたトークンが規則に合わないとき。
var ErrInvalidToken = errors.New("auth: invalid token")

// CheckCommon は iss・aud・iat・exp・jti を見る。maxTTL は iat から exp までの長さの上限。
func CheckCommon(c Claims, issuer, clientID string, now time.Time, maxTTL time.Duration) error {
	if c.Issuer != issuer {
		return ErrInvalidToken
	}
	if !slices.Contains(c.Audience, clientID) {
		return ErrInvalidToken
	}
	if c.JTI == "" || c.IssuedAt == 0 || c.Expiry == 0 {
		return ErrInvalidToken
	}
	iat, exp := time.Unix(c.IssuedAt, 0), time.Unix(c.Expiry, 0)
	if now.Add(ClockSkew).Before(iat) || !now.Before(exp.Add(ClockSkew)) {
		return ErrInvalidToken
	}
	if exp.Sub(iat) > maxTTL {
		return ErrInvalidToken
	}
	return nil
}

// CheckLogout は Back-Channel Logout のログアウトトークン（OpenID の仕様）の中身を見る。
// events に backchannel-logout があり、nonce がなく、sub か sid のどちらかがあること。
func CheckLogout(c Claims, issuer, clientID string, now time.Time) error {
	if err := CheckCommon(c, issuer, clientID, now, MaxLogoutTTL); err != nil {
		return err
	}
	ev, ok := c.Events[BackchannelEvent]
	if !ok || string(ev) != "{}" {
		return ErrInvalidToken
	}
	if c.Nonce != "" || (c.Subject == "" && c.SID == "") {
		return ErrInvalidToken
	}
	return nil
}

// CheckEvent はアカウントのイベントの中身を見る。events のキーは1つで、AccountEvents の名前。sub は人の UUID。
// 名前を返す（account.suspended など）。
func CheckEvent(c Claims, issuer, clientID string, now time.Time) (string, error) {
	if err := CheckCommon(c, issuer, clientID, now, MaxEventTTL); err != nil {
		return "", err
	}
	if len(c.Events) != 1 {
		return "", ErrInvalidToken
	}
	var name string
	for k := range c.Events {
		if !strings.HasPrefix(k, EventPrefix) {
			return "", ErrInvalidToken
		}
		name = strings.TrimPrefix(k, EventPrefix)
	}
	if !slices.Contains(AccountEvents, name) {
		return "", ErrInvalidToken
	}
	return name, nil
}
