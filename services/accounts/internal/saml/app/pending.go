package app

import (
	"context"
	"encoding/base64"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/saml/domain"
	"github.com/fumikun/hr/services/accounts/internal/saml/port"
)

// PendingIdentity は選択画面に出す ID（08-FR-23）。
type PendingIdentity struct {
	ID          uuid.UUID
	LoginID     string
	Kind        string
	DisplayName string
	Address     string // <ID>@<テナントのドメイン>
	NeedsStepUp bool   // 共用の ID で、aal2 がない（08-FR-24）
}

// PendingView は選択画面の内容。Reason が空でなければ、応答は返せない（画面に理由を出す）。
type PendingView struct {
	SPName            string
	Reason            string
	Identities        []PendingIdentity
	DefaultIdentityID *uuid.UUID // AuthnRequest の Subject/NameID に合う ID（08-FR-22）
}

// Response は SPA が ACS に自動で送る応答。
type Response struct {
	ACSURL       string
	SAMLResponse string // base64
	RelayState   string
}

// evaluation は人が応答を受けられるかの判定の結果。
type evaluation struct {
	Reason     string // 空なら受けられる
	Facts      port.Facts
	Identities []port.Identity
}

// evaluate は 08-FR-20 の順に確かめる。アカウント → 使ってよい ID → 配布期間。
func (s *Service) evaluate(ctx context.Context, c port.Caller, now time.Time) (evaluation, error) {
	f, err := s.Directory.PersonFacts(ctx, c.PersonID)
	if err != nil {
		return evaluation{}, err
	}
	if !f.Active {
		return evaluation{Reason: domain.ReasonAccountDisabled}, nil
	}
	ids, err := s.Identities.UsableIdentities(ctx, c.PersonID, now)
	if err != nil {
		return evaluation{}, err
	}
	if len(ids) == 0 {
		// 割り当てはあるが許可がない人は、ID がないのとは別の理由にする（08-FR-26）
		waiting, err := s.Identities.HasUnapproved(ctx, c.PersonID, now)
		if err != nil {
			return evaluation{}, err
		}
		if waiting {
			return evaluation{Reason: domain.ReasonNotApproved}, nil
		}
		// 使える ID はあるが、配布期間の外にある
		closed, err := s.Periods.Closed(ctx, c.PersonID, now)
		if err != nil {
			return evaluation{}, err
		}
		if closed {
			return evaluation{Reason: domain.ReasonPeriodClosed}, nil
		}
		return evaluation{Reason: domain.ReasonNoIdentity}, nil
	}
	return evaluation{Facts: f, Identities: ids}, nil
}

// loadFor は保留の要求を読み、本人のものかを確かめる。最初に開いた人を入れる。
func (s *Service) loadFor(ctx context.Context, c port.Caller, id uuid.UUID) (*Pending, error) {
	p, err := s.Store.Pending(ctx, id)
	if err != nil {
		return nil, err
	}
	if p == nil || p.Expired(s.now()) {
		return nil, ErrNotFound
	}
	if p.PersonID == nil {
		if err := s.Store.BindPending(ctx, id, c.PersonID); err != nil {
			return nil, err
		}
		p.PersonID = &c.PersonID
	} else if *p.PersonID != c.PersonID {
		// ほかの人の要求は存在しないものとして扱う
		return nil, ErrNotFound
	}
	return p, nil
}

// Pending は選択画面の内容（GET。08-FR-20〜24）。拒否のときは理由を記録する（最初の一回だけ）。
func (s *Service) Pending(ctx context.Context, c port.Caller, id uuid.UUID) (PendingView, error) {
	p, err := s.loadFor(ctx, c, id)
	if err != nil {
		return PendingView{}, err
	}
	if p.AnsweredAt != nil {
		return PendingView{}, ErrAlreadyAnswered
	}
	sp, err := s.Store.SP(ctx, p.SPID)
	if err != nil {
		return PendingView{}, err
	}
	if sp == nil {
		return PendingView{}, ErrNotFound
	}
	now := s.now()
	ev, err := s.evaluate(ctx, c, now)
	if err != nil {
		return PendingView{}, err
	}
	view := PendingView{SPName: sp.Name, Reason: ev.Reason}
	if ev.Reason != "" {
		err := s.Runner.Run(ctx, func(ctx context.Context) error {
			first, err := s.Store.MarkPendingDenied(ctx, p.ID, ev.Reason)
			if err != nil || !first {
				return err
			}
			return s.deny(ctx, c, p, ev.Reason, now)
		})
		return view, err
	}
	domainName, err := s.Tenant.TenantDomain(ctx)
	if err != nil {
		return PendingView{}, err
	}
	for _, ident := range ev.Identities {
		pi := PendingIdentity{
			ID: ident.ID, LoginID: ident.LoginID, Kind: ident.Kind, DisplayName: ident.DisplayName,
			Address:     domain.NameID(ident.LoginID, domainName),
			NeedsStepUp: domain.IsSharedKind(ident.Kind) && c.AAL != "aal2",
		}
		view.Identities = append(view.Identities, pi)
		if view.DefaultIdentityID == nil && p.NameID != "" &&
			(strings.EqualFold(p.NameID, pi.Address) || strings.EqualFold(p.NameID, ident.LoginID)) {
			v := ident.ID
			view.DefaultIdentityID = &v
		}
	}
	return view, nil
}

// deny は拒否を Buddycom のログインの記録と操作履歴に残す（同じトランザクションの中で呼ぶ）。
func (s *Service) deny(ctx context.Context, c port.Caller, p *Pending, reason string, now time.Time) error {
	sid := c.SessionID
	if err := s.Logins.RecordLogin(ctx, port.LoginRecord{PersonID: c.PersonID, Result: "denied", Reason: reason,
		SessionID: &sid, At: now}); err != nil {
		return err
	}
	return s.record(ctx, c, actDenied, "denied", reason, "saml_pending", p.ID.String(), map[string]any{"sp_id": p.SPID.String()})
}

// Respond は選んだ ID で応答を組み立てて返す（POST。08-FR-09・22〜24）。
// 応答は一度だけ返す。拒否は DeniedError、共用の ID で aal2 がないのは ErrStepUpRequired。
func (s *Service) Respond(ctx context.Context, c port.Caller, pendingID, identityID uuid.UUID) (Response, error) {
	p, err := s.loadFor(ctx, c, pendingID)
	if err != nil {
		return Response{}, err
	}
	if p.AnsweredAt != nil {
		return Response{}, ErrAlreadyAnswered
	}
	key, err := s.signingKey(ctx)
	if err != nil {
		return Response{}, err
	}
	now := s.now()
	var out Response
	var denied string
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		ev, err := s.evaluate(ctx, c, now)
		if err != nil {
			return err
		}
		if ev.Reason != "" {
			// 拒否は記録して戻る（トランザクションは閉じる）
			denied = ev.Reason
			first, err := s.Store.MarkPendingDenied(ctx, p.ID, ev.Reason)
			if err != nil || !first {
				return err
			}
			return s.deny(ctx, c, p, ev.Reason, now)
		}
		var pick *port.Identity
		for i := range ev.Identities {
			if ev.Identities[i].ID == identityID {
				pick = &ev.Identities[i]
			}
		}
		if pick == nil {
			return ErrNotUsable
		}
		if domain.IsSharedKind(pick.Kind) && c.AAL != "aal2" {
			return ErrStepUpRequired
		}
		answered, err := s.Store.MarkRequestAnswered(ctx, p.SPID, p.RequestID, now)
		if err != nil {
			return err
		}
		if !answered {
			return ErrAlreadyAnswered
		}
		if err := s.Store.MarkPendingAnswered(ctx, p.ID, now); err != nil {
			return err
		}
		sp, err := s.Store.SP(ctx, p.SPID)
		if err != nil {
			return err
		}
		// 要求のあとで SP を無効にしたら、応答は返さない
		if sp == nil || !sp.Enabled() {
			return ErrNotFound
		}
		tenant, err := s.Tenant.TenantDomain(ctx)
		if err != nil {
			return err
		}
		authTime, err := s.Sessions.SessionAuthTime(ctx, c.SessionID)
		if err != nil {
			return err
		}
		xmlResp, err := buildResponse(key, responseInput{
			Now: now, IdPEntityID: s.entityID(), SP: *sp, IdentityPrincipal: domain.NameID(pick.LoginID, tenant), RequestID: p.RequestID,
			ACSURL: p.ACSURL, AuthTime: authTime, SessionID: c.SessionID.String(),
			ClassRef: domain.AuthnContextClassRef(c.AMR), Attributes: attributesOf(*pick),
		})
		if err != nil {
			return err
		}
		idCopy := pick.ID
		sid := c.SessionID
		if err := s.Logins.RecordLogin(ctx, port.LoginRecord{IdentityID: &idCopy, PersonID: c.PersonID,
			Result: "issued", SessionID: &sid, At: now}); err != nil {
			return err
		}
		if err := s.record(ctx, c, actResponse, "success", "", "saml_pending", p.ID.String(), map[string]any{
			"sp_id": sp.ID.String(), "identity_id": pick.ID.String(), "kind": pick.Kind, "aal": c.AAL,
			"shared": domain.IsSharedKind(pick.Kind),
		}); err != nil {
			return err
		}
		out = Response{ACSURL: p.ACSURL, SAMLResponse: base64.StdEncoding.EncodeToString(xmlResp), RelayState: p.RelayState}
		return nil
	})
	if err != nil {
		return Response{}, err
	}
	if denied != "" {
		return Response{}, &DeniedError{Reason: denied}
	}
	return out, nil
}
