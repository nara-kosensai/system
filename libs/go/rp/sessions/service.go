// Package sessions は Kosensai ID でログインした人のセッションのユースケース（作る・読む・再認証・失効）。
// session の表は KOS と POS で共用なので、保存と判定をここに1つだけ置く（SPEC-21 21-FR-95。realm で分ける）。
package sessions

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	auditport "github.com/fumikun/hr/libs/go/audit/port"
	"github.com/fumikun/hr/libs/go/platform/clock"
	"github.com/fumikun/hr/libs/go/platform/idgen"
	"github.com/fumikun/hr/libs/go/platform/tx"
	"github.com/fumikun/hr/libs/go/rp/principal"
	"github.com/fumikun/hr/libs/go/rp/session"
)

// Row はセッションと、その人。
type Row struct {
	Session *session.Session
	Person  *session.Person
}

// Store はセッションの保存（sessions/pg が実装する）。見つからなければ session.ErrNotFound。
type Store interface {
	PersonByID(ctx context.Context, id uuid.UUID) (*session.Person, error)
	// Activated は既存のアクティベートの規則（管理者・幹部・本人・部門）で有効かを返す（03-FR-02）
	Activated(ctx context.Context, p *session.Person, now time.Time) (bool, error)
	InsertSession(ctx context.Context, s *session.Session, tokenHash []byte, ip string) error
	SessionByTokenHash(ctx context.Context, h []byte) (*Row, error)
	SessionByID(ctx context.Context, id uuid.UUID) (*session.Session, error)
	TouchSession(ctx context.Context, id uuid.UUID, now time.Time) error
	RevokeSession(ctx context.Context, personID, id uuid.UUID, now time.Time) error
	// RevokeRealmSessions は人の、realm の口のセッションだけを失効させる（POS の Back-Channel Logout で sub だけのとき）
	RevokeRealmSessions(ctx context.Context, personID uuid.UUID, realm string, now time.Time) (int, error)
	RevokeSessionsBySID(ctx context.Context, sid string, now time.Time) (int, error)
	UpdateOIDCLogin(ctx context.Context, sessionID, personID uuid.UUID, l *session.OIDCLogin, authTime time.Time, aal session.AAL, amr []session.Factor) error
	// SetMicrosoftLinked は学校の Microsoft の連携の有無（10-FR-73。Kosensai ID からの写し）を入れる
	SetMicrosoftLinked(ctx context.Context, id uuid.UUID, linked bool) error
}

// Service はセッションのユースケース。
type Service struct {
	Store  Store
	Runner tx.Runner
	Clock  clock.Clock
	IDs    idgen.Generator
	Audit  auditport.Recorder
	Log    *slog.Logger
}

// ResolveIn は、口（realm）のセッションの Cookie を読んで、ログイン中の人を返す。別の realm のセッションは、ないものとして扱う。
func (s *Service) ResolveIn(ctx context.Context, realm string, tok string) (*principal.Principal, error) {
	if tok == "" {
		return nil, nil
	}
	row, err := s.Store.SessionByTokenHash(ctx, session.HashToken(tok))
	if errors.Is(err, session.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	now := s.Clock.Now()
	// 別の口のセッション（KOS と POS は互いに使えない。SPEC-21 21-FR-95）
	if sessionRealm(row.Session) != realm {
		return nil, nil
	}
	// 停止した人は即時にログアウト扱い（03-FR-03）
	if !row.Session.Valid(now) || row.Person.Status != session.StatusActive {
		return nil, nil
	}
	if row.Session.NeedsTouch(now) {
		if err := s.Store.TouchSession(ctx, row.Session.ID, now); err != nil {
			s.Log.WarnContext(ctx, "identity: touch session", "err", err)
		}
	}
	return Principal(row.Person, row.Session), nil
}

// StartOIDCSessionIn は、realm（KOS か POS）の口のセッションを作る。POS の RP は realm pos を使う（SPEC-21 21-FR-91）。
func (s *Service) StartOIDCSessionIn(ctx context.Context, realm string, personID uuid.UUID, l principal.RPLogin, authTime time.Time, m principal.Meta) (string, *principal.Principal, error) {
	now := s.Clock.Now()
	p, err := s.Store.PersonByID(ctx, personID)
	if err != nil {
		return "", nil, session.ErrLoginFailed
	}
	ok, err := s.Store.Activated(ctx, p, now)
	if err != nil {
		return "", nil, err
	}
	if err := p.CanLogin(ok); err != nil {
		_ = s.audit(ctx, nil, m, "identity.login", "person", uuid.UUID(p.ID).String(), "denied", "inactive", map[string]any{"factor": "oidc"})
		return "", nil, session.ErrLoginFailed
	}
	dl := rpLogin(l)
	tok, h := session.NewToken()
	sess := &session.Session{
		ID: s.IDs.New(), Realm: realm, PersonID: p.ID, AMR: factorsOf(dl.AMR), AAL: dl.ACR, AuthTime: authTime,
		FactorTimes: map[session.Factor]time.Time{}, DeviceLabel: DeviceLabel(m.UserAgent), OIDC: &dl,
		CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(session.SessionMaxAge),
	}
	err = s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.InsertSession(ctx, sess, h, m.IP); err != nil {
			return err
		}
		if err := s.Store.SetMicrosoftLinked(ctx, p.ID, HasFederation(l.Federations, session.FederationMicrosoft)); err != nil {
			return err
		}
		return s.audit(ctx, Principal(p, sess), m, "identity.login", "person", uuid.UUID(p.ID).String(), "success", "", map[string]any{"factor": "oidc", "acr": string(dl.ACR)})
	})
	if err != nil {
		return "", nil, err
	}
	return tok, Principal(p, sess), nil
}

// ReauthOIDCSession は再認証（max_age=0 の往復）のあとに、セッションの値を新しくする。人が違えば ErrNotFound。
func (s *Service) ReauthOIDCSession(ctx context.Context, sessionID, personID uuid.UUID, l principal.RPLogin, authTime time.Time, m principal.Meta) error {
	dl := rpLogin(l)
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		cur, err := s.Store.SessionByID(ctx, sessionID)
		if err != nil {
			return err
		}
		if cur.PersonID != personID {
			return session.ErrNotFound
		}
		if err := s.Store.UpdateOIDCLogin(ctx, sessionID, personID, &dl, authTime, dl.ACR, factorsOf(dl.AMR)); err != nil {
			return err
		}
		if err := s.Store.SetMicrosoftLinked(ctx, personID, HasFederation(l.Federations, session.FederationMicrosoft)); err != nil {
			return err
		}
		return s.audit(ctx, nil, m, "identity.reauth", "session", sessionID.String(), "success", "", map[string]any{"acr": string(dl.ACR)})
	})
}

// RevokeOIDCSID は Kosensai ID の sid のセッションを失効させる（Back-Channel Logout。数を返す）。
func (s *Service) RevokeOIDCSID(ctx context.Context, sid string, m principal.Meta) (int, error) {
	var n int
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		var err error
		n, err = s.Store.RevokeSessionsBySID(ctx, sid, s.Clock.Now())
		if err != nil {
			return err
		}
		return s.audit(ctx, nil, m, "identity.sessions.backchannel", "session", sid, "success", "", map[string]any{"revoked": n})
	})
	return n, err
}

// EndRealmSessions は人の、realm（KOS か POS）の口のセッションを失効させる（POS の Back-Channel Logout。sub だけのとき）。
func (s *Service) EndRealmSessions(ctx context.Context, realm string, personID uuid.UUID, m principal.Meta) (int, error) {
	var n int
	err := s.Runner.Run(ctx, func(ctx context.Context) error {
		var err error
		n, err = s.Store.RevokeRealmSessions(ctx, personID, realm, s.Clock.Now())
		if err != nil {
			return err
		}
		return s.audit(ctx, nil, m, "identity.sessions.backchannel", "person", personID.String(), "success", "", map[string]any{"revoked": n, "realm": realm})
	})
	return n, err
}

// PersonState は KOS の人の状態（"invited"・"active"・"suspended"・"dormant"・"withdrawn"）を返す。見つからなければ ok が false。
func (s *Service) PersonState(ctx context.Context, personID uuid.UUID) (status string, ok bool, err error) {
	p, err := s.Store.PersonByID(ctx, personID)
	if errors.Is(err, session.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return string(p.Status), true, nil
}

// SessionHint は、セッションの RP 起点のログアウトに使う id_token_hint（Kosensai ID のセッションでなければ空）。
func (s *Service) SessionHint(ctx context.Context, sessionID uuid.UUID) (string, error) {
	row, err := s.Store.SessionByID(ctx, sessionID)
	if err != nil {
		return "", err
	}
	if row.OIDC == nil {
		return "", nil
	}
	return row.OIDC.IDToken, nil
}

// Logout はセッションを失効させる。代理操作の中なら、セッションの持ち主は管理者なので、管理者の id で失効させる。
func (s *Service) Logout(ctx context.Context, pr *principal.Principal, m principal.Meta) error {
	owner := *pr
	if pr.Impersonator != nil {
		owner.PersonID = pr.Impersonator.PersonID
	}
	return s.Runner.Run(ctx, func(ctx context.Context) error {
		if err := s.Store.RevokeSession(ctx, owner.PersonID, owner.SessionID, s.Clock.Now()); err != nil {
			return err
		}
		return s.audit(ctx, &owner, m, "identity.logout", "session", owner.SessionID.String(), "success", "", nil)
	})
}

// StepUpSatisfied は principal.StepUpChecker の実装。
// Kosensai ID のセッションは、ID トークンの auth_time・acr・amr で決める（再認証は OIDC の往復）。
func (s *Service) StepUpSatisfied(ctx context.Context, pr *principal.Principal, maxAge time.Duration, factors []string) (bool, error) {
	row, err := s.Store.SessionByID(ctx, pr.SessionID)
	if err != nil {
		return false, err
	}
	req := session.StepUp{MaxAge: maxAge}
	for _, f := range factors {
		req.Factors = append(req.Factors, session.Factor(f))
	}
	if row.OIDC != nil {
		return row.SatisfiesOIDC(req, s.Clock.Now()), nil
	}
	return row.Satisfies(req, s.Clock.Now()), nil
}

// Principal は人とセッションから主体を作る。
func Principal(p *session.Person, s *session.Session) *principal.Principal {
	amr := make([]string, 0, len(s.AMR))
	for _, f := range s.AMR {
		amr = append(amr, f.AMR())
	}
	if s.OIDC != nil {
		amr = append([]string(nil), s.OIDC.AMR...)
	}
	return &principal.Principal{
		PersonID: p.ID, SessionID: s.ID, LegacyID: p.LegacyID, Email: p.Email, Name: p.DisplayName,
		IsAdmin: p.IsAdmin, AdminSince: p.AdminSince, AAL: string(s.AAL), AMR: amr,
	}
}

// sessionRealm は保存された realm を返す（空は KOS。00086 より前の行と、realm を入れずに作った値）。
func sessionRealm(ss *session.Session) string {
	if ss.Realm == "" {
		return session.RealmHR
	}
	return ss.Realm
}

// rpLogin は port の RP のログインを、セッションに入れる形にする（保証レベルは aal1 か aal2）。
func rpLogin(l principal.RPLogin) session.OIDCLogin {
	acr := session.AAL1
	if l.ACR == string(session.AAL2) {
		acr = session.AAL2
	}
	return session.OIDCLogin{SID: l.SID, ACR: acr, AMR: l.AMR, IDToken: l.IDToken}
}

// factorsOf は amr（RFC 8176 の値）を、保存する形（Factor の一覧）にする。
func factorsOf(amr []string) []session.Factor {
	out := make([]session.Factor, 0, len(amr))
	for _, a := range amr {
		out = append(out, session.Factor(a))
	}
	return out
}

// HasFederation は提供元の一覧に、その名前があるか。
func HasFederation(list []string, name string) bool {
	for _, f := range list {
		if f == name {
			return true
		}
	}
	return false
}

// DeviceLabel は User-Agent から、セッションの一覧に出す短い表示名を作る（細かい版は持たない）。
func DeviceLabel(ua string) string {
	os := ""
	switch {
	case strings.Contains(ua, "iPhone"):
		os = "iPhone"
	case strings.Contains(ua, "iPad"):
		os = "iPad"
	case strings.Contains(ua, "Android"):
		os = "Android"
	case strings.Contains(ua, "Windows"):
		os = "Windows"
	case strings.Contains(ua, "Mac OS X"), strings.Contains(ua, "Macintosh"):
		os = "Mac"
	case strings.Contains(ua, "CrOS"):
		os = "ChromeOS"
	case strings.Contains(ua, "Linux"):
		os = "Linux"
	}
	br := ""
	switch {
	case strings.Contains(ua, "Edg/"):
		br = "Edge"
	case strings.Contains(ua, "Firefox/"):
		br = "Firefox"
	case strings.Contains(ua, "Chrome/"):
		br = "Chrome"
	case strings.Contains(ua, "Safari/"):
		br = "Safari"
	}
	switch {
	case os != "" && br != "":
		return br + " / " + os
	case os != "" || br != "":
		return br + os
	}
	return "不明な端末"
}

func (s *Service) audit(ctx context.Context, pr *principal.Principal, m principal.Meta, action, kind, id, result, reason string, changes map[string]any) error {
	e := auditport.Event{Action: action, ResourceKind: kind, ResourceID: id, Result: result, Reason: reason, RequestID: m.RequestID, IP: m.IP, Changes: changes}
	if pr != nil {
		e.ActorPersonID, e.ActorSessionID = pr.PersonID, pr.SessionID
	}
	return s.Audit.Record(ctx, e)
}
