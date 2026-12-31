// Package domain は AI アプリ（MCP）の接続の決まり（期限・PKCE・戻り先の検査）。標準ライブラリだけに依存する。
//
// 管理者が Claude などの AI アプリから KOS を使うための OAuth 2.1（認可コードと PKCE の S256、公開クライアント）。
// 決め事は docs/specs/24-mcp.md（SPEC-24）。
package domain

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// 期限（SPEC-24 24-FR-13）
const (
	CodeTTL     = 5 * time.Minute
	AccessTTL   = time.Hour
	RefreshTTL  = 30 * 24 * time.Hour
	RotationGap = time.Minute // 取り替えの直後の猶予（通信の失敗とみなして受ける）
	// IdleTTL は、消してよい行の猶予（期限切れ・取り消しから）
	IdleTTL = 7 * 24 * time.Hour
)

// ClientID は共通のクライアントの識別子（登録は記録しない。24-FR-10）
const ClientID = "kos-mcp"

// Scope は道具の範囲の名前（protected resource の scopes_supported）
const Scope = "kos"

var (
	// ErrInvalidRequest は認可の要求が使えないとき（400。戻り先へは飛ばさない）
	ErrInvalidRequest = errors.New("mcp: invalid authorization request")
	// ErrInvalidGrant は認可コード・リフレッシュトークンが使えないとき（invalid_grant）
	ErrInvalidGrant = errors.New("mcp: invalid grant")
	// ErrInvalidClient は client_id が違うとき
	ErrInvalidClient = errors.New("mcp: invalid client")
	// ErrNotFound は無い接続を指したとき（他人のものも含む）
	ErrNotFound = errors.New("mcp: connection not found")
	// ErrNotUsable は人が、今は管理者として使えない（停止・管理者でない・ログインできない）とき
	ErrNotUsable = errors.New("mcp: person cannot use MCP now")
	// ErrInvalidRedirect は登録の戻り先が許されないとき
	ErrInvalidRedirect = errors.New("mcp: redirect uri is not allowed")
)

// ValidChallenge は PKCE の code_challenge（S256 の結果。base64url の 43 文字）の形を確かめる。
func ValidChallenge(c string) bool {
	return len(c) == 43 && allBase64URL(c)
}

// ValidVerifier は PKCE の code_verifier（43〜128 文字の unreserved）の形を確かめる（RFC 7636 4.1）。
func ValidVerifier(v string) bool {
	if len(v) < 43 || len(v) > 128 {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '.', c == '_', c == '~':
		default:
			return false
		}
	}
	return true
}

// VerifyPKCE は code_verifier が code_challenge（S256）に合うかを、定数時間の比較で確かめる。
func VerifyPKCE(verifier, challenge string) bool {
	if !ValidVerifier(verifier) || !ValidChallenge(challenge) {
		return false
	}
	h := sha256.Sum256([]byte(verifier))
	want := base64.RawURLEncoding.EncodeToString(h[:])
	return subtle.ConstantTimeCompare([]byte(want), []byte(challenge)) == 1
}

func allBase64URL(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '_':
		default:
			return false
		}
	}
	return true
}

// RedirectAllowed は戻り先が許されるかを返す（24-FR-12）。
// 設定の URL と文字列で完全に一致するか、http のループバック（ホストは localhost か 127.0.0.1。ポートは任意。パスは /callback。
// userinfo・query・fragment なし）であること。
func RedirectAllowed(uri string, allowed []string) bool {
	if uri == "" || !printableASCII(uri) {
		return false
	}
	if slices.Contains(allowed, uri) {
		return true
	}
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return false
	}
	if strings.Contains(uri, "#") || strings.Contains(uri, "?") {
		return false
	}
	host := u.Hostname()
	if host != "localhost" && host != "127.0.0.1" {
		return false
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != p {
			return false
		}
	} else if strings.Contains(u.Host, ":") {
		// http://localhost:/callback のような空のポート
		return false
	}
	return u.Path == "/callback"
}

// AppName は戻り先のホスト名（画面に出す。claude.ai・localhost など）。読めなければ空。
func AppName(uri string) string {
	u, err := url.Parse(uri)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

func printableASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] <= 0x20 || s[i] >= 0x7f {
			return false
		}
	}
	return true
}
