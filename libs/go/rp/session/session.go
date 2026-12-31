package session

import (
	"slices"
	"time"
)

// セッションの期限（03-FR-51）
const (
	SessionIdle          = 12 * time.Hour
	SessionMaxAge        = 14 * 24 * time.Hour
	SessionTouchInterval = 5 * time.Minute
	PreSessionTTL        = 10 * time.Minute
)

// Realm はセッションの持ち主の口（KOS か POS）。別の realm の Cookie は、相手の口の要求を通さない（SPEC-21 21-FR-95）。
const (
	RealmHR  = "hr"
	RealmPOS = "pos"
)

// Session はサーバー側のセッション。
type Session struct {
	ID          [16]byte
	Realm       string // RealmHR か RealmPOS（空は hr として保存する）
	PersonID    [16]byte
	AMR         []Factor
	AAL         AAL
	AuthTime    time.Time
	FactorTimes map[Factor]time.Time
	DeviceLabel string
	// OIDC は Kosensai ID（accounts）でログインしたセッションの値。nil なら KOS の要素で作ったセッション（開発用）
	OIDC       *OIDCLogin
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
	RevokedAt  *time.Time
}

// NewSession は要素 f でログインしたセッションを作る。
func NewSession(id, personID [16]byte, f Factor, now time.Time, device string) *Session {
	return &Session{
		ID: id, PersonID: personID, AMR: []Factor{f}, AAL: AALOf([]Factor{f}), AuthTime: now,
		FactorTimes: map[Factor]time.Time{f: now}, DeviceLabel: device,
		CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(SessionMaxAge),
	}
}

// Valid は使えるセッションかを返す（無操作12時間・最長14日・失効）。
func (s *Session) Valid(now time.Time) bool {
	return s.RevokedAt == nil && now.Before(s.ExpiresAt) && now.Before(s.LastSeenAt.Add(SessionIdle))
}

// NeedsTouch は最後の利用時刻を書き込むべきかを返す（5分に1回まで）。
func (s *Session) NeedsTouch(now time.Time) bool {
	return now.Sub(s.LastSeenAt) >= SessionTouchInterval
}

// AddFactor は追加の要素（2要素目・ステップアップ）を記録する。
func (s *Session) AddFactor(f Factor, now time.Time) {
	if !slices.Contains(s.AMR, f) {
		s.AMR = append(s.AMR, f)
	}
	if s.FactorTimes == nil {
		s.FactorTimes = map[Factor]time.Time{}
	}
	s.FactorTimes[f] = now
	s.AAL = AALOf(s.AMR)
}

// StepUp は操作が求める再認証（03-FR-60）。
type StepUp struct {
	MaxAge  time.Duration
	Factors []Factor
}

// Satisfies はセッションがステップアップの条件を満たすかを返す（開発用ログインのセッションだけが使う）。
func (s *Session) Satisfies(req StepUp, now time.Time) bool {
	for _, f := range req.Factors {
		if t, ok := s.FactorTimes[f]; ok && now.Sub(t) <= req.MaxAge {
			return true
		}
	}
	return false
}

// OIDCLogin は Kosensai ID の ID トークンから受けたログインの値（RP のセッション）。
type OIDCLogin struct {
	SID     string   // Kosensai ID のセッションの sid（クライアントごと）。Back-Channel Logout の対象
	ACR     AAL      // aal1 / aal2
	AMR     []string // RFC 8176（hwk・fed・otp・rc など）
	IDToken string   // RP 起点のログアウトの id_token_hint
}

// AMREntra は、Microsoft Entra ID に直接つないだログインの印（amr の先頭に入れる。KOS・POS の共通）
const AMREntra = "entra"

// SatisfiesOIDC は Kosensai ID のセッションが、操作の再認証の条件を満たすかを返す（03-FR-60・62・63）。
// 再認証は OIDC の往復（max_age）で auth_time が進む。要素は ID トークンの amr で確かめる。
func (s *Session) SatisfiesOIDC(req StepUp, now time.Time) bool {
	if s.OIDC == nil || now.Sub(s.AuthTime) > req.MaxAge {
		return false
	}
	// Microsoft Entra ID に直接つないだログイン（AMR の先頭が entra）は、期限の内の再認証（max_age=0 の往復）だけで満たす。
	// 要素は見ない（多要素は学校の Entra の側で必須にしている。ID トークンで確かめられなくても認める方針）
	if slices.Contains(s.OIDC.AMR, AMREntra) {
		return true
	}
	// Microsoft の多要素（amr の mfa）で aal2 になったログインは、パスキー・TOTP と同じ強さとして認める
	// （ログインの方針: 2段階認証は任意で、Microsoft の mfa もそれに数える）
	if s.OIDC.ACR == AAL2 && slices.Contains(s.OIDC.AMR, "mfa") &&
		(slices.Contains(req.Factors, FactorPasskey) || slices.Contains(req.Factors, FactorTOTP)) {
		return true
	}
	for _, f := range req.Factors {
		// TOTP は2要素（aal2）の中の otp だけを認める。メールのコードだけでは足りない
		if f == FactorTOTP && s.OIDC.ACR != AAL2 {
			continue
		}
		if slices.Contains(s.OIDC.AMR, f.AMR()) {
			return true
		}
	}
	return false
}
