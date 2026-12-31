package app

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
)

// TopicSessionsEnded は人のセッションが終わったことを知らせるイベント（OpenID Connect の Back-Channel Logout。06-FR-15・41）。
// payload は sessionsEnded。SessionID が null なら、その人の全部のセッション。OIDC の購読者が読む（名前と形は oidc の app と合わせる）。
const TopicSessionsEnded = "identity.sessions.ended"

// SessionEvents は、トランザクションの中でイベントを書く（outbox.Publisher と同じ形）。
type SessionEvents interface {
	Publish(ctx context.Context, topic string, aggregateID uuid.UUID, payload any) error
}

// sessionsEnded はイベントの中身。
type sessionsEnded struct {
	PersonID  uuid.UUID  `json:"personId"`
	SessionID *uuid.UUID `json:"sessionId"`
	Reason    string     `json:"reason"` // logout・revoked・suspended・dormant
}

// publishEnded は人のセッションが終わったことを、同じトランザクションで書く。Events が nil なら何もしない。
func (s *Service) publishEnded(ctx context.Context, person uuid.UUID, session *uuid.UUID, reason string) error {
	if s.Events == nil {
		return nil
	}
	return s.Events.Publish(ctx, TopicSessionsEnded, person, sessionsEnded{PersonID: person, SessionID: session, Reason: reason})
}

// EndSessionByRP は RP 起点のログアウト（06-FR-40）で、人のセッションを一つ終える。
// 要求にはログインが要らない（id_token_hint の sid で、人とセッションが決まっている）。
// 既に終わっていれば、何もしない（成功にする）。
func (s *Service) EndSessionByRP(ctx context.Context, personID, sessionID uuid.UUID, m Meta) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		err := s.Store.RevokeSession(ctx, personID, sessionID, s.Clock.Now())
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := s.publishEnded(ctx, personID, &sessionID, "logout"); err != nil {
			return err
		}
		return s.audit(ctx, nil, m, "identity.session.end_rp", "session", sessionID.String(), "success", "", nil)
	})
}
