// Package domain は FedCM（SPEC-07）の規則。標準ライブラリだけを使う。
package domain

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// 既定のスコープ（scope を省いたとき。07-FR-07）
var DefaultScopes = []string{"openid", "profile", "email"}

// basicScopes は、同意の画面なしに disclosure_text_shown で保存してよいスコープ（07-FR-07）。
// これより広いスコープは、同意の画面（continue_on）を出す。
var basicScopes = []string{"openid", "profile", "email"}

var (
	// ErrUnauthenticated は、ログインしていない・別の人の要求（401）
	ErrUnauthenticated = errors.New("fedcm: not signed in")
	// ErrForbidden は、Origin・クライアント・アカウントの状態が要求を許さない（403）
	ErrForbidden = errors.New("fedcm: forbidden")
	// ErrInvalidRequest は、要求の中身が足りない・誤っている（400）
	ErrInvalidRequest = errors.New("fedcm: invalid request")
)

// Params は id_assertion の params（RP が FedCM の要求に載せる。PKCE と戻り先）。
type Params struct {
	// RequestURI は PAR で送った要求（PAR を要るクライアント）。ある場合、PKCE などは PAR の中身を使う
	RequestURI          string `json:"request_uri,omitempty"`
	CodeChallenge       string `json:"code_challenge,omitempty"`
	CodeChallengeMethod string `json:"code_challenge_method,omitempty"`
	RedirectURI         string `json:"redirect_uri,omitempty"`
	Scope               string `json:"scope,omitempty"`
}

// ParseParams は params の JSON を読む（07-FR-06）。request_uri（PAR）があればそれだけでよい。
// なければ、PKCE（S256 の code_challenge）と redirect_uri がそろっていること（PAR を要らないクライアント）。
func ParseParams(raw string) (Params, error) {
	var p Params
	if raw == "" || json.Unmarshal([]byte(raw), &p) != nil {
		return Params{}, ErrInvalidRequest
	}
	if p.RequestURI != "" {
		return p, nil
	}
	if p.CodeChallenge == "" || p.CodeChallengeMethod != "S256" || p.RedirectURI == "" {
		return Params{}, ErrInvalidRequest
	}
	return p, nil
}

// Scopes は params の scope を、空白で分けた一覧にする（空なら既定）。
func Scopes(scope string) []string {
	if f := strings.Fields(scope); len(f) > 0 {
		return f
	}
	return slices.Clone(DefaultScopes)
}

// BasicOnly は、すべてのスコープが基本の範囲（同意の画面なしに保存できる）かを返す。
func BasicOnly(scopes []string) bool {
	for _, s := range scopes {
		if !slices.Contains(basicScopes, s) {
			return false
		}
	}
	return len(scopes) > 0
}

// OriginAllowed は Origin が許可オリジンの一覧に、文字列として完全に一致するかを返す（07-FR-05）。
func OriginAllowed(origin string, allowed []string) bool {
	if origin == "" || origin == "null" {
		return false
	}
	return slices.Contains(allowed, origin)
}
