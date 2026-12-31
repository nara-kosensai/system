package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/outbox"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/libs/go/rp/session"
	"github.com/fumikun/hr/libs/go/rp/sessions"
	"github.com/fumikun/hr/services/system/internal/identity/domain"
	"github.com/fumikun/hr/services/system/internal/identity/port"
)

// Service は KOS の ID の側のユースケース（Kosensai ID の RP のセッション・人の状態・二者承認・招待）。
// ログイン（パスキー・TOTP・外部のアカウント・メールのコード）は Kosensai ID（services/accounts）が持つ。
type Service struct {
	Store    Store
	Runner   tx.Runner
	Clock    clock.Clock
	IDs      idgen.Generator
	Audit    auditport.Recorder
	Log      *slog.Logger
	DevLogin bool
	// performers は、ほかのモジュールの二者承認の操作（RegisterDual で入れる）。操作の名前で引く
	performers map[string]DualPerformer
	// Events は人の状態の変化を、変更と同じ tx で書く（購読者: Buddycom の同期など。nil なら書かない）
	Events outbox.Publisher
}

// TopicPersonStatus は KOS の人の状態（停止・休眠・退会・再開）が変わったこと（payload は {"personId"}）。
const TopicPersonStatus = "identity.person.status"

// Login はログインの結果（セッションの Cookie の値と、主体）。
type Login struct {
	Token     string
	Principal *port.Principal
}

// issueSession は人のセッションを作る（開発用ログインだけが使う）。
func (s *Service) issueSession(ctx context.Context, p *domain.Person, f domain.Factor, m Meta) (*Login, error) {
	now := s.Clock.Now()
	ok, err := s.Store.Activated(ctx, p, now)
	if err != nil {
		return nil, err
	}
	if err := p.CanLogin(ok); err != nil {
		_ = s.audit(ctx, nil, m, "identity.login", "person", uuid.UUID(p.ID).String(), "denied", "inactive", map[string]any{"factor": f})
		return nil, domain.ErrLoginFailed
	}
	tok, h := session.NewToken()
	sess := domain.NewSession(s.IDs.New(), p.ID, f, now, sessions.DeviceLabel(m.UserAgent))
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.InsertSession(ctx, sess, h, m.IP); err != nil {
			return err
		}
		pr := sessions.Principal(p, sess)
		return s.audit(ctx, pr, m, "identity.login", "person", uuid.UUID(p.ID).String(), "success", "", map[string]any{"factor": f})
	})
	if err != nil {
		return nil, err
	}
	return &Login{Token: tok, Principal: sessions.Principal(p, sess)}, nil
}

// Resolve は Cookie の値からログイン中の人を返す。無効なら nil。管理者が代理操作の中なら、代理される人の主体を返す（impersonate.go）。
func (s *Service) Resolve(ctx context.Context, tok string) (*port.Principal, error) {
	pr, err := s.ResolveIn(ctx, domain.RealmHR, tok)
	if err != nil || pr == nil || !pr.IsAdmin {
		return pr, err
	}
	return s.actingAs(ctx, pr)
}

// Suspend は人を KOS で停止し、全セッションを失効させる（03-FR-03）。Kosensai ID の停止は呼び出し側が先に行う。
func (s *Service) Suspend(ctx context.Context, pr *port.Principal, personID uuid.UUID, m Meta) error {
	if personID == pr.PersonID {
		return domain.ErrSelf
	}
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.SetStatus(ctx, personID, domain.StatusSuspended); err != nil {
			return err
		}
		n, err := s.Store.RevokeAllSessions(ctx, personID, s.Clock.Now())
		if err != nil {
			return err
		}
		return s.audit(ctx, pr, m, "identity.person.suspend", "person", personID.String(), "success", "", map[string]any{"revoked_sessions": n})
	})
}

// Reactivate は停止を解く。
func (s *Service) Reactivate(ctx context.Context, pr *port.Principal, personID uuid.UUID, m Meta) error {
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.SetStatus(ctx, personID, domain.StatusActive); err != nil {
			return err
		}
		return s.audit(ctx, pr, m, "identity.person.activate", "person", personID.String(), "success", "", nil)
	})
}

// RevokeAll は人の全セッションを失効させる（管理者）。
func (s *Service) RevokeAll(ctx context.Context, pr *port.Principal, personID uuid.UUID, m Meta) (int, error) {
	var n int
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		var err error
		if n, err = s.Store.RevokeAllSessions(ctx, personID, s.Clock.Now()); err != nil {
			return err
		}
		return s.audit(ctx, pr, m, "identity.sessions.revoke_all", "person", personID.String(), "success", "", map[string]any{"revoked_sessions": n})
	})
	return n, err
}

// DevUser は開発用ログインの一覧の一人（ログイン画面のテストアカウント）。
type DevUser struct {
	Email   string
	Name    string
	IsAdmin bool
	Labels  []string
}

// DevUsers は開発用ログインの人の一覧を返す。開発用ログインが無効なら存在しないものとして扱う。
func (s *Service) DevUsers(ctx context.Context) ([]DevUser, error) {
	if !s.DevLogin {
		return nil, domain.ErrNotFound
	}
	// ログインの前に読むので、行レベルセキュリティでは団体の所属が見えない。システムの仕事として読む
	return s.Store.DevUsers(tx.WithSystem(ctx), s.Clock.Now())
}

// DevLoginAs は開発用ログイン（03-FR-80。条件は config で検査済み）。
func (s *Service) DevLoginAs(ctx context.Context, email string, m Meta) (*Login, error) {
	if !s.DevLogin {
		return nil, domain.ErrNotFound
	}
	p, err := s.Store.PersonByEmail(ctx, normalizeEmail(email))
	if err != nil {
		return nil, domain.ErrLoginFailed
	}
	return s.issueSession(ctx, p, domain.FactorDev, m)
}

func (s *Service) audit(ctx context.Context, pr *port.Principal, m Meta, action, kind, id, result, reason string, changes map[string]any) error {
	e := auditport.Event{Action: action, ResourceKind: kind, ResourceID: id, Result: result, Reason: reason, RequestID: m.RequestID, IP: m.IP, Changes: changes}
	if pr != nil {
		e.ActorPersonID, e.ActorSessionID = pr.PersonID, pr.SessionID
	}
	return s.Audit.Record(ctx, e)
}

// Meta は要求の付帯情報（監査・セッションの表示用）。port と同じ。
type Meta = port.Meta

// sessions は POS（services/pos）と共通のセッションのユースケース。KOS は realm hr で使う。
func (s *Service) sessions() *sessions.Service {
	return &sessions.Service{Store: s.Store, Runner: s.Runner, Clock: s.Clock, IDs: s.IDs, Audit: s.Audit, Log: s.Log}
}

// ResolveIn は、口（realm）のセッションの Cookie を読んで、ログイン中の人を返す。別の realm のセッションは、ないものとして扱う。
func (s *Service) ResolveIn(ctx context.Context, realm string, tok string) (*port.Principal, error) {
	return s.sessions().ResolveIn(ctx, realm, tok)
}

// Logout はセッションを失効させる。
func (s *Service) Logout(ctx context.Context, pr *port.Principal, m Meta) error {
	return s.sessions().Logout(ctx, pr, m)
}

// StepUpSatisfied は port.StepUpChecker の実装。
func (s *Service) StepUpSatisfied(ctx context.Context, pr *port.Principal, maxAge time.Duration, factors []string) (bool, error) {
	return s.sessions().StepUpSatisfied(ctx, pr, maxAge, factors)
}
