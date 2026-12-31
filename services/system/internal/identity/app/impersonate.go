package app

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/fumikun/hr/libs/go/rp/session"
	"github.com/fumikun/hr/services/system/internal/identity/domain"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

// actingAs は、管理者のセッションが代理している人があれば、その人の主体を返す（代理の元は管理者）。
// 相手がいない・使えない（停止など）なら、管理者のまま返す。
func (s *Service) actingAs(ctx context.Context, pr *port.Principal) (*port.Principal, error) {
	target, ok, err := s.Store.ActingPerson(ctx, pr.SessionID)
	if err != nil || !ok {
		return pr, err
	}
	p, err := s.Store.PersonByID(ctx, target)
	if errors.Is(err, domain.ErrNotFound) {
		return pr, nil
	}
	if err != nil {
		return nil, err
	}
	if p.Status != session.StatusActive {
		// 行も消す（停止が解けたときに、知らないうちに代理操作が再開しないように）
		return pr, s.Store.ClearActing(ctx, pr.SessionID)
	}
	out := *pr
	out.PersonID, out.LegacyID, out.Email, out.Name = p.ID, p.LegacyID, p.Email, p.DisplayName
	out.IsAdmin, out.AdminSince = p.IsAdmin, p.AdminSince
	out.Impersonator = &port.Impersonator{PersonID: pr.PersonID, Name: pr.Name}
	return &out, nil
}

// StartActing は管理者が、人として操作し始める（代理操作）。自分自身・存在しない人・使えない人は拒む。
func (s *Service) StartActing(ctx context.Context, pr *port.Principal, personID uuid.UUID, m Meta) error {
	if pr == nil || !pr.IsAdmin {
		return domain.ErrNotAllowed
	}
	if pr.Impersonator != nil {
		return domain.ErrActingAlready
	}
	if personID == pr.PersonID {
		return domain.ErrSelf
	}
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		p, err := s.Store.PersonByID(ctx, personID)
		if err != nil {
			return err
		}
		if p.Status != session.StatusActive {
			return domain.ErrPersonInactive
		}
		if err := s.Store.SetActing(ctx, pr.SessionID, personID, s.Clock.Now()); err != nil {
			return err
		}
		return s.audit(ctx, pr, m, "identity.impersonate.start", "person", personID.String(), "success", "", nil)
	})
}

// StopActing は代理操作を終え、管理者に戻る。代理操作の中でなければ何もしない。
func (s *Service) StopActing(ctx context.Context, pr *port.Principal, m Meta) error {
	if pr == nil || pr.Impersonator == nil {
		return nil
	}
	admin := &port.Principal{PersonID: pr.Impersonator.PersonID, SessionID: pr.SessionID}
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.ClearActing(ctx, pr.SessionID); err != nil {
			return err
		}
		return s.audit(ctx, admin, m, "identity.impersonate.stop", "person", pr.PersonID.String(), "success", "", nil)
	})
}

// RecordActing は代理操作の中の変更（GET 以外）を、管理者の操作として一件残す（09-FR-49）。
func (s *Service) RecordActing(ctx context.Context, pr *port.Principal, m Meta, operation, result string) error {
	admin := &port.Principal{PersonID: pr.Impersonator.PersonID, SessionID: pr.SessionID}
	return s.audit(ctx, admin, m, "identity.impersonate.act", "person", pr.PersonID.String(), result, "", map[string]any{"operation": operation})
}
