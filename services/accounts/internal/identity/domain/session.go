package domain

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

// Session はサーバー側のセッション。
type Session struct {
	ID          [16]byte
	PersonID    [16]byte
	AMR         []Factor
	AAL         AAL
	AuthTime    time.Time
	FactorTimes map[Factor]time.Time
	DeviceLabel string
	CreatedAt   time.Time
	LastSeenAt  time.Time
	ExpiresAt   time.Time
	RevokedAt   *time.Time
	// SignupInvite は、このログインが登録チケット（KOS の招待の id）で行われたときの値（空なら無し）
	SignupInvite string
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
	// PasskeyAbsentOnly が真なら、パスキー以外の要素はパスキーを持たない人だけに許す（03-FR-62）
	PasskeyAbsentOnly bool
}

// Satisfies はセッションがステップアップの条件を満たすかを返す。
func (s *Session) Satisfies(req StepUp, now time.Time, hasPasskey bool) bool {
	for _, f := range req.Factors {
		if f != FactorPasskey && req.PasskeyAbsentOnly && hasPasskey {
			continue
		}
		if t, ok := s.FactorTimes[f]; ok && now.Sub(t) <= req.MaxAge {
			return true
		}
	}
	return false
}
