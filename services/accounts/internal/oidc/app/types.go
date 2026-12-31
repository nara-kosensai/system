package app

import (
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/oidc/domain"
)

// 操作の監査の名前（SPEC-06 §8）
const (
	actClientCreate  = "oidc.client.create"
	actClientUpdate  = "oidc.client.update"
	actClientDelete  = "oidc.client.delete"
	actClientSecret  = "oidc.client.secret_reveal"
	actKeyCreate     = "oidc.key.create"
	actKeyPromote    = "oidc.key.promote"
	actKeyExpire     = "oidc.key.expire"
	actKeyEmergency  = "oidc.key.emergency"
	actCodeIssue     = "oidc.code.issue"
	actCodeReuse     = "oidc.code.reuse"
	actTokenRevoke   = "oidc.token.revoke"
	actRefreshReuse  = "oidc.refresh.reuse"
	actConsentGrant  = "oidc.consent.grant"
	actConsentDeny   = "oidc.consent.deny"
	actConsentRevoke = "oidc.consent.revoke"
	actSignupTicket  = "oidc.signup_ticket"
)

// 二者承認の操作（identity の二者承認に登録する名前）
const (
	ActionClientCreate = "oidc.client.create"
	ActionClientUpdate = "oidc.client.update"
	ActionClientDelete = "oidc.client.delete"
	ActionKeyEmergency = "oidc.key.emergency"
)

// 一度だけ渡す秘密の保存期間（一覧の CSV と同じ 24 時間）
const revealTTL = 24 * time.Hour

// 認可要求の保存期間（保留の要求）と、認可コードの期限（06-FR-06）
const (
	authRequestTTL = 10 * time.Minute
	codeTTL        = 60 * time.Second
)

// PAR の request_uri の期限（06-FR-03）
const PARTTL = 60 * time.Second

// リフレッシュトークンの期限（06-FR-13）。無操作は14日、系列の最長は30日
const (
	RefreshIdleTTL   = 14 * 24 * time.Hour
	RefreshFamilyTTL = 30 * 24 * time.Hour
)

// private_key_jwt の assertion の exp は、今から5分以内に限る。jti は exp の後も60秒覚える（06-FR-08）
const (
	assertionMaxLifetime = 5 * time.Minute
	assertionJTIGrace    = 60 * time.Second
)

// ログアウトトークンの期限（06-FR-41）。送ってから2分まで
const LogoutTokenTTL = 2 * time.Minute

// ID トークンの期限（06-FR-10）
const IDTokenLifetime = 5 * time.Minute

var (
	ErrNotFound     = errors.New("oidc: not found")
	ErrConflict     = errors.New("oidc: conflict")
	ErrBadRequest   = errors.New("oidc: bad request")
	ErrUnavailable  = errors.New("oidc: unavailable (signing key envelope is not configured)")
	ErrNotAllowed   = errors.New("oidc: not allowed")
	ErrRevealDenied = errors.New("oidc: secret reveal is not available to this caller")
	ErrNotRequested = errors.New("oidc: the request is not the caller's")
	ErrNoConsent    = errors.New("oidc: no consent to revoke")
)

// Client は登録の1件（秘密は含まない）。
type Client = domain.Client

// ClientInput は登録・変更の入力。
type ClientInput = domain.ClientInput

// AuthParams は認可要求の中身（保留の行の params）。
type AuthParams struct {
	RedirectURI         string   `json:"redirectUri"`
	State               string   `json:"state,omitempty"`
	Nonce               string   `json:"nonce,omitempty"`
	CodeChallenge       string   `json:"codeChallenge"`
	CodeChallengeMethod string   `json:"codeChallengeMethod"`
	Scopes              []string `json:"scopes"`
	Prompt              []string `json:"prompt,omitempty"`
	MaxAge              *int64   `json:"maxAge,omitempty"`
	ACRValues           []string `json:"acrValues,omitempty"`
	LoginHint           string   `json:"loginHint,omitempty"`
}

// AuthRequestRow は認可要求の1行。
type AuthRequestRow struct {
	ID         uuid.UUID
	ClientID   string
	Params     AuthParams
	PersonID   *uuid.UUID
	SessionID  *uuid.UUID
	AuthTime   *time.Time
	ACR        string
	AMR        []string
	AnsweredAt *time.Time
	ConsentAt  *time.Time // 同意の画面で答えた時刻（prompt=consent のため）
	// SignupInvite は登録チケットの招待の id（認可要求に付いたもの。答えたときは、ログインがそれと一致したものだけ残す）
	SignupInvite string
	CreatedAt    time.Time
	ExpiresAt    time.Time
}

// RefreshRow はリフレッシュトークンの1行（ハッシュで引く。06-FR-13）。
type RefreshRow struct {
	ID              uuid.UUID
	FamilyID        uuid.UUID
	ClientID        string
	PersonID        uuid.UUID
	SessionID       *uuid.UUID
	AuthRequestID   *uuid.UUID
	Scopes          []string
	Audience        []string
	IssuedAt        time.Time
	IdleExpiresAt   time.Time
	FamilyExpiresAt time.Time
	UsedAt          *time.Time
	RevokedAt       *time.Time
	DPoPJKT         string // 束縛した DPoP の鍵の thumbprint。空なら束縛なし（機密のみ。06-FR-14）
}

// ConsentRow は同意の1行（人 × クライアント。06-FR-31）。一覧では名前とロゴも持つ。
type ConsentRow struct {
	PersonID  uuid.UUID
	ClientID  string
	Name      string
	LogoURL   string
	Scopes    []string
	GrantedAt time.Time
}

// PushedRow は PAR の要求の1行（request_uri の先。06-FR-03）。
type PushedRow struct {
	ClientID string
	Params   string // 押し付けた中身（form の形）
}

// TokenRow は発行したアクセストークン（jti）の1行。
type TokenRow struct {
	JTI           uuid.UUID
	AuthRequestID *uuid.UUID
	ClientID      string
	PersonID      uuid.UUID
	SessionID     *uuid.UUID
	Scopes        []string
	Audience      []string
	IssuedAt      time.Time
	ExpiresAt     time.Time
	RevokedAt     *time.Time
	JKT           string // DPoP の鍵の thumbprint（cnf.jkt）。空なら bearer（06-FR-14）
}

// SessionClientRow は、人がどのクライアントにどのセッション（sid）で SSO したかの1行（06-FR-41）。
type SessionClientRow struct {
	SessionID   uuid.UUID
	ClientID    string
	PersonID    uuid.UUID
	SID         string
	CreatedAt   time.Time
	LoggedOutAt *time.Time
}

// SessionsEnded は identity が出すイベント（人のセッションが終わった）の中身。SessionID が nil なら、その人の全部。
// identity の TopicSessionsEnded の payload と同じ形（モジュールをまたいで import しないため、ここに写す）。
type SessionsEnded struct {
	PersonID  uuid.UUID  `json:"personId"`
	SessionID *uuid.UUID `json:"sessionId"`
	Reason    string     `json:"reason"` // logout・revoked・suspended・dormant
}

// KeyRow は署名鍵の1行（秘密鍵は封じたまま）。
type KeyRow struct {
	KID         string
	PublicJWK   []byte
	PrivateEnc  []byte
	State       domain.KeyState
	CreatedAt   time.Time
	ActivatedAt *time.Time
	RetiredAt   *time.Time
}

// CodeUse は認可コードを使う結果（Store.UseCode）。
type CodeUse struct {
	RequestID uuid.UUID
	Found     bool
	Used      bool // 2回目以降（再利用）
	Expired   bool
}
