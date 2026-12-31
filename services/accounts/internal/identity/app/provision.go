package app

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/identity/domain"
)

// TopicAccountLifecycle は人の状態・写しが変わったことを知らせるイベント（KOS への同期。KOSENSAI_ID_PLAN.md §4）。
// payload は中身（メール・表示名）を持たない。購読者が配る時点の値を読む（PII を outbox に残さない）。
const TopicAccountLifecycle = "account.lifecycle"

// lifecycle はイベントの payload。
type lifecycle struct {
	PersonID uuid.UUID `json:"personId"`
	Event    string    `json:"event"` // created・updated・suspended・activated・dormant・withdrawn
}

// publishLifecycle は人の状態・写しの変化を同じトランザクションで書く。Events が nil なら何もしない。
func (s *Service) publishLifecycle(ctx context.Context, person uuid.UUID, event string) error {
	if s.Events == nil {
		return nil
	}
	return s.Events.Publish(ctx, TopicAccountLifecycle, person, lifecycle{PersonID: person, Event: event})
}

// Provision は KOS（サービスの token）が渡した id の人を作るか、メールと表示名を更新する（PUT /internal/accounts/{id}）。
// 作った人は未登録（アクティベートなし）なので、登録が終わるまでログインできない（Activated）。
func (s *Service) Provision(ctx context.Context, client string, id uuid.UUID, email, displayName string, m Meta) (bool, error) {
	email = normalizeEmail(email)
	name := strings.TrimSpace(displayName)
	if !validEmail(email) || name == "" || utf8.RuneCountInString(name) > 100 {
		return false, domain.ErrInvalid
	}
	var created bool
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		var err error
		created, err = s.Store.UpsertAccount(ctx, id, email, name, s.Clock.Now())
		if err != nil {
			return err
		}
		ev := "updated"
		if created {
			ev = "created"
		}
		if err := s.publishLifecycle(ctx, id, ev); err != nil {
			return err
		}
		return s.audit(ctx, nil, m, "identity.account.provision", "person", id.String(), "success", "", map[string]any{"client": client, "created": created})
	})
	return created, err
}

// ProvisionSuspend は KOS（サービス）の要求で人を停止する（全セッションを失効させる。03-FR-03）。
func (s *Service) ProvisionSuspend(ctx context.Context, client string, personID uuid.UUID, m Meta) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.SetStatus(ctx, personID, domain.StatusSuspended); err != nil {
			return err
		}
		n, err := s.Store.RevokeAllSessions(ctx, personID, s.Clock.Now())
		if err != nil {
			return err
		}
		if err := s.publishEnded(ctx, personID, nil, "suspended"); err != nil {
			return err
		}
		if err := s.publishLifecycle(ctx, personID, "suspended"); err != nil {
			return err
		}
		return s.audit(ctx, nil, m, "identity.person.suspend", "person", personID.String(), "success", "", map[string]any{"client": client, "revoked_sessions": n})
	})
}

// withdrawnName は退会した人の表示名（匿名化の後）。
const withdrawnName = "退会したユーザー"

// ProvisionWithdraw は KOS（サービス）の要求で人を退会させる（匿名化）。冪等: 既に退会していれば何も変えず、イベントも出さない。
// 全セッションの失効と RP への通知（account.withdrawn）・資格情報の削除は、同じトランザクションで行う（退会の一貫性）。
func (s *Service) ProvisionWithdraw(ctx context.Context, client string, personID uuid.UUID, m Meta) error {
	anon := domain.AnonymisedEmailPrefix + personID.String() + domain.AnonymisedEmailSuffix
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		changed, err := s.Store.WithdrawAccount(ctx, personID, anon, withdrawnName, s.Clock.Now())
		if err != nil {
			return err
		}
		if !changed {
			return nil
		}
		if err := s.publishEnded(ctx, personID, nil, "withdrawn"); err != nil {
			return err
		}
		if err := s.publishLifecycle(ctx, personID, "withdrawn"); err != nil {
			return err
		}
		return s.audit(ctx, nil, m, "identity.person.withdraw", "person", personID.String(), "success", "", map[string]any{"client": client})
	})
}

// ProvisionActivate は KOS（サービス）の要求で停止を解く。
func (s *Service) ProvisionActivate(ctx context.Context, client string, personID uuid.UUID, m Meta) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.SetStatus(ctx, personID, domain.StatusActive); err != nil {
			return err
		}
		if err := s.publishLifecycle(ctx, personID, "activated"); err != nil {
			return err
		}
		return s.audit(ctx, nil, m, "identity.person.activate", "person", personID.String(), "success", "", map[string]any{"client": client})
	})
}

func validEmail(e string) bool {
	at := strings.Index(e, "@")
	return e != "" && at > 0 && at < len(e)-1 && len(e) <= 254 && !strings.ContainsAny(e, " \t\r\n")
}
