package app

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/rp/sessions"
	"github.com/fumikun/hr/services/system/internal/identity/domain"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

// StartOIDCSession は Kosensai ID で認証された人の KOS のセッションを作る（RP のログインの最後の段）。
// 人が KOS に登録されていて有効でなければ、セッションは作らない（ErrLoginFailed）。
func (s *Service) StartOIDCSession(ctx context.Context, personID uuid.UUID, l port.RPLogin, authTime time.Time, m port.Meta) (string, *port.Principal, error) {
	return s.sessions().StartOIDCSessionIn(ctx, domain.RealmHR, personID, l, authTime, m)
}

// ApplyAccountStatus は Kosensai ID からの状態の変化を写す（停止・休眠・退会）。KOS のセッションは全部失効させる。
// active に戻すときは、セッションは作らない（次のログインで入る）。status は "active"・"suspended"・"dormant"・"withdrawn"。
func (s *Service) ApplyAccountStatus(ctx context.Context, personID uuid.UUID, status string, reason string, m port.Meta) error {
	st := domain.Status(status)
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.SetStatus(ctx, personID, st); err != nil {
			return err
		}
		n := 0
		if st != domain.StatusActive {
			var err error
			n, err = s.Store.RevokeAllSessions(ctx, personID, s.Clock.Now())
			if err != nil {
				return err
			}
		}
		if err := s.publishPersonStatus(ctx, personID); err != nil {
			return err
		}
		return s.audit(ctx, nil, m, "identity.person.status", "person", personID.String(), "success", reason, map[string]any{"status": status, "revoked_sessions": n})
	})
}

// ApplyAccountProfile は Kosensai ID からのメールと表示名と連携の提供元を写す（account.updated）。
// federations は学生の確認（10-FR-73）に使う。提供元に microsoft がなければ、学校の Microsoft の連携はないものとして閉じる。
func (s *Service) ApplyAccountProfile(ctx context.Context, personID uuid.UUID, email, displayName string, federations []string, m port.Meta) error {
	if email == "" || displayName == "" {
		return domain.ErrInvitationInvalid
	}
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.UpdatePersonProfile(ctx, personID, email, displayName); err != nil {
			return err
		}
		if err := s.Store.SetMicrosoftLinked(ctx, personID, sessions.HasFederation(federations, domain.FederationMicrosoft)); err != nil {
			return err
		}
		return s.audit(ctx, nil, m, "identity.person.profile", "person", personID.String(), "success", "", nil)
	})
}

// EndAllSessions は人の全部のセッションを失効させる（Back-Channel Logout で sid がない場合）。
func (s *Service) EndAllSessions(ctx context.Context, personID uuid.UUID, m port.Meta) (int, error) {
	var n int
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		var err error
		n, err = s.Store.RevokeAllSessions(ctx, personID, s.Clock.Now())
		if err != nil {
			return err
		}
		return s.audit(ctx, nil, m, "identity.sessions.backchannel", "person", personID.String(), "success", "", map[string]any{"revoked": n})
	})
	return n, err
}

// publishPersonStatus は人の状態が変わったことを、同じ tx の中で書く（利用の許可の同期の購読者が使う）。
func (s *Service) publishPersonStatus(ctx context.Context, person uuid.UUID) error {
	if s.Events == nil {
		return nil
	}
	return s.Events.Publish(ctx, TopicPersonStatus, person, map[string]string{"personId": person.String()})
}

// ReauthOIDCSession は再認証（max_age=0 の往復）のあとに、セッションの値を新しくする。人が違えば ErrNotFound。
func (s *Service) ReauthOIDCSession(ctx context.Context, sessionID, personID uuid.UUID, l port.RPLogin, authTime time.Time, m port.Meta) error {
	return s.sessions().ReauthOIDCSession(ctx, sessionID, personID, l, authTime, m)
}

// RevokeOIDCSID は Kosensai ID の sid のセッションを失効させる（Back-Channel Logout。数を返す）。
func (s *Service) RevokeOIDCSID(ctx context.Context, sid string, m port.Meta) (int, error) {
	return s.sessions().RevokeOIDCSID(ctx, sid, m)
}

// PersonState は KOS の人の状態を返す。見つからなければ ok が false。
func (s *Service) PersonState(ctx context.Context, personID uuid.UUID) (status string, ok bool, err error) {
	return s.sessions().PersonState(ctx, personID)
}

// SessionHint は、セッションの RP 起点のログアウトに使う id_token_hint（Kosensai ID のセッションでなければ空）。
func (s *Service) SessionHint(ctx context.Context, sessionID uuid.UUID) (string, error) {
	return s.sessions().SessionHint(ctx, sessionID)
}
